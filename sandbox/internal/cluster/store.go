package cluster

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"reflect"

	"github.com/lib/pq"
)

const schema = `
CREATE TABLE IF NOT EXISTS lksb_nodes (
 id text PRIMARY KEY, seen timestamptz NOT NULL, report jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS lksb_turns (
 tenant text PRIMARY KEY, dispatched timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS lksb_tasks (
 id text PRIMARY KEY, tenant text NOT NULL, owner text NOT NULL, request_key text NOT NULL,
 spec jsonb NOT NULL, state text NOT NULL, recovery_from text NOT NULL DEFAULT '', node_id text NOT NULL DEFAULT '',
 arch text NOT NULL DEFAULT '', kernel text NOT NULL DEFAULT '', template text NOT NULL DEFAULT '',
 provisioned boolean NOT NULL DEFAULT false, deleting boolean NOT NULL DEFAULT false,
 failure text NOT NULL DEFAULT '', result bytea,
 created timestamptz NOT NULL DEFAULT now(), queued timestamptz NOT NULL DEFAULT now(),
 placed timestamptz, ready timestamptz, first_exec timestamptz,
 last_used timestamptz NOT NULL DEFAULT now(), disk_ms bigint NOT NULL DEFAULT 0, boot_ms bigint NOT NULL DEFAULT 0,
 UNIQUE(tenant,owner,request_key)
);
CREATE INDEX IF NOT EXISTS lksb_tasks_dispatch ON lksb_tasks(state,node_id,queued);
CREATE INDEX IF NOT EXISTS lksb_tasks_owner ON lksb_tasks(tenant,owner,created);
`

// One control service owns reconciliation for a schema. A separate transaction
// lock makes quota checks and placement atomic even across concurrent HTTP calls.
func leader(ctx context.Context, db *sql.DB) (*sql.Conn, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var ok bool
	err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext(current_database() || current_schema()), 19021)").Scan(&ok)
	if err != nil || !ok {
		conn.Close()
		if err == nil {
			err = errors.New("this database already has an active sandbox server")
		}
		return nil, err
	}
	return conn, nil
}
func transaction(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext(current_database() || current_schema()), 19022)"); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

const reserved = `('starting','running','executing','stopping','recovery')`
const columns = `id,tenant,owner,spec,state,node_id,arch,kernel,template,provisioned,deleting,failure,result,
 created,queued,placed,ready,first_exec,disk_ms,boot_ms,recovery_from`

type scanner interface{ Scan(...any) error }

func scanTask(row scanner) (Task, error) {
	var t Task
	var spec, result []byte
	err := row.Scan(&t.ID, &t.Tenant, &t.Owner, &spec, &t.State, &t.Node, &t.Arch, &t.Kernel, &t.Template, &t.Provisioned, &t.Deleting, &t.Failure, &result, &t.Created, &t.Queued, &t.Placed, &t.Ready, &t.FirstExec, &t.DiskMS, &t.BootMS, &t.RecoveryFrom)
	if err == nil {
		err = json.Unmarshal(spec, &t.Spec)
	}
	if err == nil && len(result) > 0 {
		err = json.Unmarshal(result, &t.Result)
	}
	return t, err
}

type store struct {
	db      *sql.DB
	limits  Limits
	workers []string
}

func (s store) admit(ctx context.Context, tx *sql.Tx, p Principal) error {
	var tenant, owner, queued int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE tenant=$1),count(*) FILTER(WHERE tenant=$1 AND owner=$2),
	count(*) FILTER(WHERE state='queued') FROM lksb_tasks WHERE state IN `+reserved+` OR state='queued'`, p.Tenant, p.Owner).Scan(&tenant, &owner, &queued)
	if err != nil {
		return err
	}
	if tenant >= s.limits.Tenant || owner >= s.limits.User {
		return problem(429, "concurrent sandbox quota reached")
	}
	if queued >= s.limits.Queue {
		return problem(429, "sandbox queue is full")
	}
	return nil
}
func (s store) submit(ctx context.Context, p Principal, key string, spec Spec) (Task, error) {
	tx, err := transaction(ctx, s.db)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	prev, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM lksb_tasks WHERE tenant=$1 AND owner=$2 AND request_key=$3", p.Tenant, p.Owner, key))
	if err == nil {
		if !reflect.DeepEqual(prev.Spec, spec) {
			return Task{}, problem(409, "idempotency key already used with a different request")
		}
		return prev, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Task{}, err
	}
	if err = s.admit(ctx, tx, p); err != nil {
		return Task{}, err
	}
	id, err := newID()
	if err != nil {
		return Task{}, err
	}
	b, err := json.Marshal(spec)
	if err != nil {
		return Task{}, err
	}
	t, err := scanTask(tx.QueryRowContext(ctx, `INSERT INTO lksb_tasks(id,tenant,owner,request_key,spec,state)
	VALUES($1,$2,$3,$4,$5,'queued') RETURNING `+columns, id, p.Tenant, p.Owner, key, string(b)))
	if err != nil {
		return t, err
	}
	return t, tx.Commit()
}
func (s store) owned(ctx context.Context, p Principal, id string) (Task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, "SELECT "+columns+" FROM lksb_tasks WHERE id=$1 AND tenant=$2 AND owner=$3", id, p.Tenant, p.Owner))
	if errors.Is(err, sql.ErrNoRows) {
		err = problem(http.StatusNotFound, "sandbox not found")
	}
	return t, err
}
func (s store) list(ctx context.Context, p Principal, before string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM lksb_tasks WHERE tenant=$1 AND owner=$2 AND state<>'deleted'
	AND ($3='' OR id>$3) ORDER BY id LIMIT 100`, p.Tenant, p.Owner, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s store) heartbeat(ctx context.Context, id string, r Report) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO lksb_nodes(id,seen,report) VALUES($1,clock_timestamp(),$2)
	ON CONFLICT(id) DO UPDATE SET seen=excluded.seen, report=excluded.report`, id, string(b))
	return err
}
func (s store) online(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM lksb_nodes WHERE id=$1 AND seen>now()-$2*interval '1 second')", id, offlineAfter.Seconds()).Scan(&ok)
	return ok, err
}
func (s store) place(ctx context.Context) (bool, error) {
	tx, err := transaction(ctx, s.db)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, tenant, node, arch, kernel, template string
	err = tx.QueryRowContext(ctx, `SELECT q.id,q.tenant,n.id,n.report->>'arch',n.report->>'kernel_sha256',n.report->>'template_version'
	FROM lksb_tasks q LEFT JOIN lksb_turns turn ON turn.tenant=q.tenant
	CROSS JOIN lksb_nodes n
	CROSS JOIN LATERAL (SELECT COALESCE(sum((r.spec->>'cpus')::int),0) cpu,
	 COALESCE(sum((r.spec->>'memory_mib')::int),0) mem,count(*) FILTER(WHERE state='starting') starts
	 FROM lksb_tasks r WHERE r.node_id=n.id AND r.state IN `+reserved+`) used
	WHERE q.state='queued' AND n.id=ANY($1) AND n.seen>now()-$2*interval '1 second'
	AND n.report->>'runtime'='firecracker' AND (n.report->'profiles') ? (q.spec->>'storage')
	AND COALESCE(NULLIF(q.arch,''),q.spec->>'arch',n.report->>'arch')=n.report->>'arch'
	AND (q.kernel='' OR q.kernel=n.report->>'kernel_sha256') AND (q.template='' OR q.template=n.report->>'template_version')
	AND used.cpu+(q.spec->>'cpus')::int <= (n.report->>'allocatable_cpus')::int
	AND used.mem+(q.spec->>'memory_mib')::int <= (n.report->>'allocatable_memory_mib')::int
	AND used.starts < (n.report->>'start_slots')::int
	ORDER BY turn.dispatched NULLS FIRST,q.queued,q.id,(n.id=q.node_id),used.mem,n.id LIMIT 1`, pq.Array(s.workers), offlineAfter.Seconds()).Scan(&id, &tenant, &node, &arch, &kernel, &template)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE lksb_tasks SET state='starting',node_id=$2,arch=$3,kernel=$4,template=$5,
	placed=clock_timestamp(),ready=NULL,first_exec=NULL,failure='' WHERE id=$1 AND state='queued'`, id, node, arch, kernel, template)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lksb_turns VALUES($1,clock_timestamp())
	ON CONFLICT(tenant) DO UPDATE SET dispatched=excluded.dispatched`, tenant); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (s store) action(ctx context.Context, p Principal, id, op string) error {
	tx, err := transaction(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM lksb_tasks WHERE id=$1 AND tenant=$2 AND owner=$3 FOR UPDATE", id, p.Tenant, p.Owner))
	if errors.Is(err, sql.ErrNoRows) {
		return problem(404, "sandbox not found")
	}
	if err != nil {
		return err
	}
	next := t.State
	switch op {
	case "start":
		if t.Spec.Kind != "session" || t.Deleting {
			return conflict(t.State)
		}
		switch t.State {
		case "running", "queued", "starting":
			return nil
		case "stopped":
			if err := s.admit(ctx, tx, p); err != nil {
				return err
			}
			next = "queued"
		default:
			return conflict(t.State)
		}
	case "stop":
		if t.Spec.Kind != "session" {
			return conflict(t.State)
		}
		switch t.State {
		case "running":
			next = "stopping"
		case "stopped", "stopping":
			return nil
		default:
			return conflict(t.State)
		}
	case "delete":
		if t.Deleting || t.State == "deleted" {
			return nil
		}
		switch t.State {
		case "running":
			next = "stopping"
		case "queued", "failed", "completed":
			if t.Provisioned {
				next = "removing"
			} else {
				next = "deleted"
			}
		case "stopped":
			next = "removing"
		case "starting", "stopping", "executing", "recovery", "removing": // Reconciliation drains and retires the disk.
		default:
			return conflict(t.State)
		}
		t.Deleting = true
	default:
		return problem(400, "unknown lifecycle operation")
	}
	_, err = tx.ExecContext(ctx, `UPDATE lksb_tasks SET state=$2,deleting=$3,result=CASE WHEN $2='deleted' THEN NULL ELSE result END,queued=CASE WHEN $2='queued' THEN now() ELSE queued END
	WHERE id=$1`, id, next, t.Deleting)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s store) transition(ctx context.Context, t Task, next, reason string) error {
	var result any
	if t.Result != nil {
		b, err := json.Marshal(t.Result)
		if err != nil {
			return err
		}
		result = b
	}
	update, err := s.db.ExecContext(ctx, `UPDATE lksb_tasks SET state=$4,failure=$5,provisioned=$6,result=CASE WHEN $4='deleted' THEN NULL ELSE COALESCE($7::bytea,result) END,
	recovery_from=CASE WHEN $4='recovery' THEN state ELSE '' END,
	disk_ms=$8,boot_ms=$9,ready=CASE WHEN (state='starting' OR recovery_from='starting') AND $4='running' THEN now() ELSE ready END,last_used=now()
	WHERE id=$1 AND node_id=$2 AND state=$3`, t.ID, t.Node, t.State, next, reason, t.Provisioned, result, t.DiskMS, t.BootMS)
	if err == nil {
		var count int64
		count, err = update.RowsAffected()
		if err == nil && count != 1 {
			return errors.New("sandbox assignment changed during reconciliation")
		}
		if err == nil {
			log.Printf("tenant=%s owner=%s sandbox=%s node=%s state=%s->%s", t.Tenant, t.Owner, t.ID, t.Node, t.State, next)
		}
	}
	return err
}

// A cleanly stopped disk can be retired through any node mounting its profile.
func (s store) cleanupNode(ctx context.Context, t Task) (string, error) {
	var node string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM lksb_nodes
	WHERE id=ANY($1) AND seen>now()-$2*interval '1 second' AND report->'profiles' ? $3
	ORDER BY (id=$4) DESC,id LIMIT 1`, pq.Array(s.workers), offlineAfter.Seconds(), t.Spec.Storage, t.Node).Scan(&node)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil || node == t.Node {
		return node, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE lksb_tasks SET node_id=$2 WHERE id=$1 AND state='removing' AND node_id=$3", t.ID, node, t.Node)
	return node, err
}
func (s store) due(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id FROM lksb_tasks t LEFT JOIN lksb_nodes n ON t.node_id=n.id
	WHERE t.state='removing' OR (n.seen>now()-$1*interval '1 second' AND n.id=ANY($3) AND (
	t.state IN ('starting','executing','stopping','recovery')
	OR (t.state='running' AND (t.spec->>'kind'='job' OR t.deleting OR
	($2>0 AND t.last_used < now()-$2*interval '1 second') OR NOT (n.report->'live' ? t.id)))))
	ORDER BY t.last_used`, offlineAfter.Seconds(), s.limits.IdleSeconds, pq.Array(s.workers))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
func (s store) idle(ctx context.Context, id string) (bool, error) {
	var idle bool
	err := s.db.QueryRowContext(ctx, `SELECT $2>0 AND last_used<now()-$2*interval '1 second' FROM lksb_tasks WHERE id=$1`, id, s.limits.IdleSeconds).Scan(&idle)
	return idle, err
}
func (s store) touch(ctx context.Context, id string, exec bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lksb_tasks SET last_used=now(),first_exec=CASE WHEN $2 THEN COALESCE(first_exec,now()) ELSE first_exec END WHERE id=$1`, id, exec)
	return err
}
