package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

func unpackTree(r io.Reader, tmp string) (tree, error) {
	dir, err := os.MkdirTemp(tmp, "tree-")
	if err != nil {
		return tree{}, err
	}
	if r != nil {
		if err = snapshot.Unpack(r, dir, FilesFormat); err != nil {
			return tree{}, err
		}
	}
	return inspect(dir)
}
func revisionTree(ctx context.Context, p snapshot.Profile, id, tmp string) (tree, error) {
	if id == "" {
		return unpackTree(nil, tmp)
	}
	r, err := p.Download(ctx, id)
	if err != nil {
		return tree{}, err
	}
	defer r.Close()
	t, err := unpackTree(r, tmp)
	if err != nil {
		return tree{}, fmt.Errorf("read workspace revision %s: %w", id, err)
	}
	return t, nil
}

// Update merges from the session's own immutable base. Retrying after a lost
// CAS rereads HEAD and reevaluates the same draft, including path conflicts.
func Update(ctx context.Context, p snapshot.Profile, view View, req wire.Request) (wire.Result, error) {
	var result wire.Result
	if err := req.ValidateTool(); err != nil {
		return result, err
	}
	tmp, err := os.MkdirTemp("", "likedocker-project-")
	if err != nil {
		return result, err
	}
	defer snapshot.RemoveTree(tmp)
	dump, err := os.Create(filepath.Join(tmp, "draft.tar.gz"))
	if err != nil {
		return result, err
	}
	defer dump.Close()
	baseID, err := view.Export(ctx, dump)
	if err != nil {
		return result, err
	}
	if _, err = dump.Seek(0, 0); err != nil {
		return result, err
	}
	draft, err := unpackTree(dump, tmp)
	if err != nil {
		return result, err
	}
	base, err := revisionTree(ctx, p, baseID, tmp)
	if err != nil {
		return result, err
	}
	for {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		head, err := p.Head(ctx)
		if err != nil {
			return result, err
		}
		one, err := os.MkdirTemp(tmp, "merge-")
		if err != nil {
			return result, err
		}
		out, retry, err := updateAtHead(ctx, p, view, req, baseID, head, base, draft, one)
		snapshot.RemoveTree(one)
		if !retry || err != nil {
			return out, err
		}
	}
}

func updateAtHead(ctx context.Context, p snapshot.Profile, view View, req wire.Request, baseID string, head snapshot.Head, base, draft tree, tmp string) (wire.Result, bool, error) {
	report := &wire.WorkspaceResult{Base: baseID, Revision: head.Revision}
	out := wire.Result{Workspace: report}
	if len(req.Resolve) > 0 && req.Revision != head.Revision {
		report.Status = "stale_revision"
		return out, false, nil
	}
	latest := base
	var err error
	if head.Revision != baseID {
		latest, err = revisionTree(ctx, p, head.Revision, tmp)
		if err != nil {
			return out, false, err
		}
	}
	saving := req.Op == wire.ProjectSave
	selected, conflicts := merge(base, draft, latest, req.Resolve, saving)
	if len(conflicts) > 0 {
		report.Status, report.Conflicts = "conflict", conflicts
		return out, false, nil
	}
	report.Status = "synced"
	publish := saving && !sameView(selected, latest)
	if saving {
		report.Status = "saved"
	}
	if !publish && sameView(selected, draft) && baseID == head.Revision && baseID != "" {
		return out, false, nil
	}
	dir := filepath.Join(tmp, "merged")
	if err = os.Mkdir(dir, 0700); err != nil {
		return out, false, err
	}
	if err = materialize(dir, selected); err != nil {
		return out, false, err
	}
	archive, err := os.Create(filepath.Join(tmp, "merged.tar.gz"))
	if err != nil {
		return out, false, err
	}
	defer archive.Close()
	if err = snapshot.Pack(archive, dir, FilesFormat); err != nil {
		return out, false, err
	}
	if publish {
		var key [12]byte
		if _, err = rand.Read(key[:]); err != nil {
			return out, false, err
		}
		id := hex.EncodeToString(key[:])
		if _, err = archive.Seek(0, 0); err != nil {
			return out, false, err
		}
		if err = p.Upload(ctx, id, archive); err != nil {
			return out, false, err
		}
		won, err := p.Advance(ctx, head, id)
		if err != nil {
			return out, false, err
		}
		if !won {
			// An immutable bucket can disallow deletion. A losing candidate is
			// unreachable and must not block rebasing the session's draft.
			if cleanupErr := p.DiscardRevision(ctx, id); cleanupErr != nil {
				log.Printf("retain unpublished workspace revision %s: %v", id, cleanupErr)
			}
			return out, true, nil
		}
		report.Revision = id
	}
	if _, err = archive.Seek(0, 0); err == nil {
		err = view.Install(ctx, archive, report.Revision)
	}
	if err != nil {
		if publish {
			return out, false, fmt.Errorf("workspace revision %s was published, local checkout failed; sync the preserved draft: %w", report.Revision, err)
		}
		return out, false, err
	}
	return out, false, nil
}
