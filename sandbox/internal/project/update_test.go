package project

import (
	"bytes"
	"context"
	"crypto/md5"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

func workingCopy(t *testing.T) Slot {
	t.Helper()
	dir := t.TempDir()
	work := filepath.Join(dir, "workspace")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	slot := Slot(filepath.Join(dir, "view"))
	if err := slot.Adopt(work); err != nil {
		t.Fatal(err)
	}
	return slot
}

func put(t *testing.T, s Slot, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Work(), name), []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, s Slot, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.Work(), name))
	if err != nil || string(data) != want {
		t.Fatalf("%s: got %q, want %q (%v)", name, data, want, err)
	}
}

// The fixture can interrupt an upload after receiving its body or turn down
// a pointer update after the immutable revision has already been uploaded.
type objectFixture struct {
	mu      sync.Mutex
	objects map[string][]byte
	fail    string
}

func (f *objectFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := r.URL.Path
	data, ok := f.objects[key]
	etag := fmt.Sprintf("\"%x\"", md5.Sum(data))
	switch r.Method {
	case http.MethodGet:
		if !ok {
			http.Error(w, "missing", 404)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write(data)
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "interrupted", 400)
			return
		}
		if (f.fail == "archive" && strings.HasSuffix(key, ".tar.gz")) || (f.fail == "head" && strings.HasSuffix(key, "/HEAD")) {
			http.Error(w, "injected write failure", 400)
			return
		}
		if (r.Header.Get("If-None-Match") == "*" && ok) || (r.Header.Get("If-Match") != "" && r.Header.Get("If-Match") != etag) {
			w.WriteHeader(412)
			return
		}
		f.objects[key] = body
		if f.fail == "lost-ack" && strings.HasSuffix(key, "/HEAD") {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				panic(err)
			}
			conn.Close()
			return
		}
		w.Header().Set("ETag", fmt.Sprintf("\"%x\"", md5.Sum(body)))
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func TestFailedPublishPreservesDraftAndHead(t *testing.T) {
	for _, kind := range []string{"directory", "s3-archive", "s3-head"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			var p snapshot.Profile
			var fail, repair func()
			if kind == "directory" {
				p.Directory = t.TempDir()
				lock := filepath.Join(p.Directory, "HEAD.lock")
				fail = func() {
					if err := os.Rename(lock, lock+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(lock, 0700); err != nil {
						t.Fatal(err)
					}
				}
				repair = func() {
					if err := os.Remove(lock); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(lock+".saved", lock); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				f := &objectFixture{objects: map[string][]byte{}}
				server := httptest.NewServer(f)
				defer server.Close()
				t.Setenv("AWS_ACCESS_KEY_ID", "test")
				t.Setenv("AWS_SECRET_ACCESS_KEY", "fixture-test")
				p = snapshot.Profile{Bucket: "tasks", Region: "us-east-1", Endpoint: server.URL}
				if err := p.CheckConditions(ctx); err != nil {
					t.Fatal(err)
				}
				fail = func() { f.mu.Lock(); defer f.mu.Unlock(); f.fail = strings.TrimPrefix(kind, "s3-") }
				repair = func() { f.mu.Lock(); defer f.mu.Unlock(); f.fail = "" }
			}
			save := wire.Request{Op: wire.ProjectSave}
			a, b := workingCopy(t), workingCopy(t)
			put(t, a, "a", "complete")
			initial, err := Update(ctx, p, a, save)
			if err != nil {
				t.Fatal(err)
			}
			put(t, a, "a", "pending")
			put(t, a, "b", "in same batch")
			fail()
			if _, err = Update(ctx, p, a, save); err == nil {
				t.Fatal("failed publish reported success")
			}
			if base, err := a.Base(); err != nil || base != initial.Workspace.Revision {
				t.Fatalf("base changed: %q %v", base, err)
			}
			content(t, a, "a", "pending")
			if _, err = Update(ctx, p, b, wire.Request{Op: wire.ProjectSync}); err != nil {
				t.Fatal(err)
			}
			content(t, b, "a", "complete")
			if _, err = os.Stat(filepath.Join(b.Work(), "b")); !os.IsNotExist(err) {
				t.Fatalf("partial batch visible: %v", err)
			}
			repair()
			final, err := Update(ctx, p, a, save)
			if err != nil {
				t.Fatal(err)
			}
			if final.Workspace.Revision == initial.Workspace.Revision {
				t.Fatal("retry failed to advance")
			}
			if _, err = Update(ctx, p, b, wire.Request{Op: wire.ProjectSync}); err != nil {
				t.Fatal(err)
			}
			content(t, b, "b", "in same batch")
		})
	}
}

func TestCorruptAndIncompleteCheckoutPreserveView(t *testing.T) {
	s := workingCopy(t)
	put(t, s, "draft", "private")
	data, err := os.CreateTemp(t.TempDir(), "bad")
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	if _, err = data.Write(bytes.Repeat([]byte{0}, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err = data.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if err = s.Install(context.Background(), data, ""); err == nil {
		t.Fatal("accepted incomplete archive")
	}
	content(t, s, "draft", "private")
}

func TestLostS3CommitResponseLeavesReadableRevision(t *testing.T) {
	f := &objectFixture{objects: map[string][]byte{}, fail: "lost-ack"}
	server := httptest.NewServer(f)
	defer server.Close()
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "fixture-test")
	p := snapshot.Profile{Bucket: "tasks", Region: "us-east-1", Endpoint: server.URL}
	a, b := workingCopy(t), workingCopy(t)
	put(t, a, "report", "complete")
	ctx := context.Background()
	if _, err := Update(ctx, p, a, wire.Request{Op: wire.ProjectSave}); err == nil {
		t.Fatal("expected lost response")
	}
	out, err := Update(ctx, p, b, wire.Request{Op: wire.ProjectSync})
	if err != nil {
		t.Fatal(err)
	}
	content(t, b, "report", "complete")
	retry, err := Update(ctx, p, a, wire.Request{Op: wire.ProjectSave})
	if err != nil || retry.Workspace.Revision != out.Workspace.Revision {
		t.Fatalf("retry: %+v %v", retry, err)
	}
}

func TestDirectoryDeletionConflictsWithNewChild(t *testing.T) {
	p := snapshot.Profile{Directory: t.TempDir()}
	a, b := workingCopy(t), workingCopy(t)
	if err := os.Mkdir(filepath.Join(a.Work(), "d"), 0755); err != nil {
		t.Fatal(err)
	}
	put(t, a, "d/old", "old")
	update := func(s Slot, op string) *wire.WorkspaceResult {
		r, err := Update(context.Background(), p, s, wire.Request{Op: op})
		if err != nil {
			t.Fatal(err)
		}
		return r.Workspace
	}
	update(a, wire.ProjectSave)
	update(b, wire.ProjectSync)
	if err := os.RemoveAll(filepath.Join(a.Work(), "d")); err != nil {
		t.Fatal(err)
	}
	update(a, wire.ProjectSave)
	put(t, b, "d/new", "new")
	r := update(b, wire.ProjectSave)
	if r.Status != "conflict" || len(r.Conflicts) != 1 || r.Conflicts[0] != "d" {
		t.Fatalf("directory conflict: %+v", r)
	}
	content(t, b, "d/new", "new")
}
