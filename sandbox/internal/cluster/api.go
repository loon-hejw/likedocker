package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/tools"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func writeError(w http.ResponseWriter, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		log.Printf("sandbox API: %v", err)
		ae = &apiError{code: 500, message: "control service error"}
	}
	if ae.code == 429 || ae.code == 503 {
		w.Header().Set("Retry-After", "2")
	}
	body := map[string]any{"error": ae.message}
	if ae.unknown {
		body["outcome_unknown"] = true
	}
	jsonReply(w, ae.code, body)
}
func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/nodes/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, ok := s.cfg.Workers[id]; !ok || !peer(r, id) {
			http.Error(w, "registered worker certificate required", 403)
			return
		}
		var rep Report
		if err := decode(http.MaxBytesReader(w, r.Body, 1<<20), &rep); err != nil || rep.Kernel == "" || rep.Template == "" || rep.Runtime != "firecracker" || rep.CPUs < 0 || rep.Memory < 0 || rep.StartSlots < 1 {
			http.Error(w, "invalid worker report", 400)
			return
		}
		if err := s.store.heartbeat(r.Context(), id, rep); err != nil {
			writeError(w, err)
			return
		}
		jsonReply(w, 200, struct{}{})
	})
	handle := func(pattern, perm string, f func(http.ResponseWriter, *http.Request, Principal) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			p, ok := s.cfg.authenticate(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, problem(401, "verified identity required"))
				return
			}
			if perm != "" && !p.allows(perm) {
				writeError(w, problem(403, "permission required: "+perm))
				return
			}
			if id := r.PathValue("id"); id != "" && !wire.ValidID(id) {
				writeError(w, problem(404, "sandbox not found"))
				return
			}
			if err := f(w, r, p); err != nil {
				writeError(w, err)
			}
		})
	}
	handle("POST /v1/sandboxes", "manage", func(w http.ResponseWriter, r *http.Request, p Principal) error {
		key := r.Header.Get("Idempotency-Key")
		if len(key) == 0 || len(key) > 128 {
			return problem(400, "provide an Idempotency-Key of 1..128 bytes")
		}
		var spec Spec
		if err := decode(http.MaxBytesReader(w, r.Body, 64<<10), &spec); err != nil {
			return problem(400, "invalid sandbox specification")
		}
		if err := spec.normalize(p); err != nil {
			return problem(400, err.Error())
		}
		if spec.Kind == "job" && !p.allows("execute") {
			return problem(403, "execute permission required for jobs")
		}
		t, err := s.store.submit(r.Context(), p, key, spec)
		if err != nil {
			return err
		}
		w.Header().Set("Location", "/v1/sandboxes/"+t.ID)
		return s.show(w, r.Context(), 202, t)
	})
	handle("GET /v1/sandboxes", "read", func(w http.ResponseWriter, r *http.Request, p Principal) error {
		after := r.URL.Query().Get("after")
		if after != "" && !wire.ValidID(after) {
			return problem(400, "invalid pagination cursor")
		}
		rows, err := s.store.list(r.Context(), p, after)
		if err != nil {
			return err
		}
		for i := range rows {
			if err := s.availability(r.Context(), &rows[i]); err != nil {
				return err
			}
		}
		jsonReply(w, 200, rows)
		return nil
	})
	handle("GET /v1/sandboxes/{id}", "read", func(w http.ResponseWriter, r *http.Request, p Principal) error {
		t, err := s.store.owned(r.Context(), p, r.PathValue("id"))
		if err != nil {
			return err
		}
		return s.show(w, r.Context(), 200, t)
	})
	for op, pattern := range map[string]string{"start": "POST /v1/sandboxes/{id}/start", "stop": "POST /v1/sandboxes/{id}/stop", "delete": "DELETE /v1/sandboxes/{id}"} {
		handle(pattern, "manage", func(w http.ResponseWriter, r *http.Request, p Principal) error {
			id := r.PathValue("id")
			if _, err := s.store.owned(r.Context(), p, id); err != nil {
				return err
			}
			release, ok := s.locks.enter(r.Context(), id, true)
			if !ok {
				return r.Context().Err()
			}
			defer release()
			if err := s.store.action(r.Context(), p, id, op); err != nil {
				return err
			}
			t, err := s.store.owned(r.Context(), p, id)
			if err != nil {
				return err
			}
			return s.show(w, r.Context(), 202, t)
		})
	}
	handle("POST /v1/sandboxes/{id}/call", "", func(w http.ResponseWriter, r *http.Request, p Principal) error {
		var req wire.Request
		if err := decode(http.MaxBytesReader(w, r.Body, wire.MaxMessage), &req); err != nil {
			return problem(400, "invalid tool request")
		}
		out, err := s.call(r.Context(), p, r.PathValue("id"), req)
		if err != nil {
			return err
		}
		jsonReply(w, 200, out)
		return nil
	})
	handle("/v1/sandboxes/{id}/mcp", "", func(w http.ResponseWriter, r *http.Request, p Principal) error {
		if !p.allows("read") && !p.allows("execute") {
			return problem(403, "tool permission required")
		}
		t, err := s.store.owned(r.Context(), p, r.PathValue("id"))
		if err != nil {
			return err
		}
		if t.Spec.Kind != "session" || t.State == "deleted" {
			return conflict(t.State)
		}
		h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
			return tools.Server(func(ctx context.Context, req wire.Request) (wire.Result, error) { return s.call(ctx, p, t.ID, req) }, t.Spec.Workspace != "")
		}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
		r.Body = http.MaxBytesReader(w, r.Body, wire.MaxMessage)
		h.ServeHTTP(w, r)
		return nil
	})
	handle("GET /v1/nodes", "nodes", func(w http.ResponseWriter, r *http.Request, _ Principal) error {
		type node struct {
			ID   string    `json:"id"`
			Seen time.Time `json:"last_seen"`
			Report
		}
		rows, err := s.store.db.QueryContext(r.Context(), "SELECT id,seen,report FROM lksb_nodes ORDER BY id")
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []node{}
		for rows.Next() {
			var n node
			var raw []byte
			if err = rows.Scan(&n.ID, &n.Seen, &raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &n.Report); err != nil {
				return err
			}
			if _, ok := s.cfg.Workers[n.ID]; ok {
				out = append(out, n)
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		jsonReply(w, 200, out)
		return nil
	})
	return mux
}
func (s *server) availability(ctx context.Context, t *Task) error {
	switch t.State {
	case "starting", "running", "executing", "stopping", "removing", "recovery":
		ok, err := s.store.online(ctx, t.Node)
		if err != nil {
			return err
		}
		if !ok || s.clients[t.Node] == nil {
			t.State = "unknown"
			t.Failure = "worker unavailable; awaiting reconciliation"
		}
	}
	return nil
}
func (s *server) show(w http.ResponseWriter, ctx context.Context, status int, t Task) error {
	if err := s.availability(ctx, &t); err != nil {
		return err
	}
	jsonReply(w, status, t)
	return nil
}
func (s *server) call(ctx context.Context, p Principal, id string, req wire.Request) (wire.Result, error) {
	var empty wire.Result
	if err := req.ValidateTool(); err != nil {
		return empty, problem(400, err.Error())
	}
	perm := "execute"
	if req.Op == "read" {
		perm = "read"
	}
	if !p.allows(perm) {
		return empty, problem(403, "permission required: "+perm)
	}
	if _, err := s.store.owned(ctx, p, id); err != nil {
		return empty, err
	}
	release, ok := s.locks.enter(ctx, id, true)
	if !ok {
		return empty, ctx.Err()
	}
	defer release()
	t, err := s.store.owned(ctx, p, id)
	if err != nil {
		return empty, err
	}
	if err = s.availability(ctx, &t); err != nil {
		return empty, err
	}
	if t.State == "unknown" {
		return empty, problem(503, "worker unavailable")
	}
	if t.State != "running" || t.Spec.Kind != "session" || t.Deleting {
		return empty, conflict(t.State)
	}
	if req.IsProject() && t.Spec.Workspace == "" {
		return empty, problem(400, "sandbox has no project workspace")
	}
	if err = s.store.touch(ctx, id, false); err != nil {
		return empty, err
	}
	out, err := s.rpc(ctx, t, "call", req)
	if err != nil {
		return empty, unknownOutcome("worker reply unavailable; tool outcome unknown, request was not replayed")
	}
	if out.Error != "" || out.Result == nil {
		if req.Op == "exec" && out.State == "running" {
			return empty, unknownOutcome("command outcome unknown; request was not replayed: " + out.Error)
		}
		return empty, problem(502, "sandbox tool: "+out.Error)
	}
	if err = s.store.touch(ctx, id, req.Op == "exec" && out.Result.ExitCode == 0 && !out.Result.TimedOut); err != nil {
		return empty, unknownOutcome("result accounting failed; request was not replayed")
	}
	return *out.Result, nil
}
