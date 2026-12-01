package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/rpc"
	"github.com/hejw/likedocker/internal/workspace"
	"golang.org/x/sync/semaphore"
)

type remoteForkView struct {
	url    string
	client *http.Client
}

func (v remoteForkView) fetch(ctx context.Context, part string, f *os.File) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.url+part, nil)
	if err != nil {
		return "", err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fork export: worker HTTP %d", resp.StatusCode)
	}
	err = filetree.CopyLimited(f, resp.Body, filetree.DefaultArchiveBytes)
	return resp.Header.Get(rpc.BaseHeader), err
}
func (v remoteForkView) Export(ctx context.Context, f *os.File) (string, error) {
	return v.fetch(ctx, "workspace", f)
}
func (v remoteForkView) Install(ctx context.Context, f *os.File, rev string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, v.url+"workspace", struct{ io.Reader }{f})
	if err != nil {
		return err
	}
	req.Header.Set(rpc.BaseHeader, rev)
	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fork import: worker HTTP %d", resp.StatusCode)
	}
	return nil
}

// Reserve space for both the archives and their expanded working copies.
var forkScratch = semaphore.NewWeighted(8 << 30)

func (s *server) mergeRemote(ctx context.Context, w http.ResponseWriter, parent, child Task) error {
	const scratch = 8 * filetree.DefaultArchiveBytes
	if err := forkScratch.Acquire(ctx, scratch); err != nil {
		return err
	}
	defer forkScratch.Release(scratch)
	view := func(t Task) remoteForkView {
		return remoteForkView{s.cfg.Workers[t.Node] + "/internal/fork-files/" + t.Spec.backend() + "/" + t.ID + "/", s.clients[t.Node]}
	}
	base, err := os.CreateTemp("", "likedocker-merge-base-")
	if err != nil {
		return err
	}
	defer os.Remove(base.Name())
	defer base.Close()
	c := view(child)
	if _, err = c.fetch(ctx, "base", base); err != nil {
		return err
	}
	if _, err = base.Seek(0, 0); err != nil {
		return err
	}
	report, err := workspace.MergeFork(ctx, base, c, view(parent))
	if err != nil {
		return err
	}
	status := http.StatusOK
	if report.Rejected() {
		status = http.StatusConflict
	}
	jsonReply(w, status, report)
	return nil
}

// Only mTLS-authenticated controller requests reach this transport. The
// controller holds both task gates throughout the three-way merge.
func serveForkFiles(w http.ResponseWriter, r *http.Request, view workspace.View, baseFile string) {
	switch r.PathValue("part") {
	case "base":
		if r.Method != http.MethodGet || baseFile == "" {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(baseFile)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		defer f.Close()
		if err = filetree.CopyLimited(w, f, filetree.DefaultArchiveBytes); err != nil {
			panic(http.ErrAbortHandler)
		}
	case "workspace":
		f, err := os.CreateTemp("", "likedocker-fork-files-")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		switch r.Method {
		case http.MethodGet:
			var base string
			base, err = view.Export(r.Context(), f)
			w.Header().Set(rpc.BaseHeader, base)
			if err == nil {
				_, err = f.Seek(0, 0)
			}
			if err == nil {
				if err = filetree.CopyLimited(w, f, filetree.DefaultArchiveBytes); err != nil {
					panic(http.ErrAbortHandler)
				}
			}
		case http.MethodPut:
			err = filetree.CopyLimited(f, r.Body, filetree.DefaultArchiveBytes)
			if err == nil {
				_, err = f.Seek(0, 0)
			}
			if err == nil {
				err = view.Install(r.Context(), f, r.Header.Get(rpc.BaseHeader))
			}
		default:
			err = errors.New("expected GET or PUT")
		}
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, filetree.ErrArchiveLimit) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, err.Error(), status)
		}
	default:
		http.NotFound(w, r)
	}
}

func (w sessionWorker) forkFiles(out http.ResponseWriter, r *http.Request, id string) {
	err := w.b.Manager.WithForkView(r.Context(), id, func(v workspace.View, base string) {
		serveForkFiles(out, r, v, base)
	})
	if err != nil {
		http.Error(out, err.Error(), 409)
	}
}
