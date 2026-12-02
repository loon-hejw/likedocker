package isolation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestJobWorkspacePublishesSanitizedGeneration(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("rootful jobs only")
	}
	parent := t.TempDir()
	taskDir := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(parent, "workspace")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(src, "input")
	if err := os.WriteFile(original, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "original")
	if err := os.Link(original, outside); err != nil {
		t.Fatal(err)
	}

	job := func(ctx context.Context, path string, run func(string) error) error {
		return WithJobWorkspace(ctx, path, taskDir, func(dir string) (bool, error) { return true, run(dir) })
	}
	err := job(t.Context(), src, func(dir string) error {
		in := filepath.Join(dir, "input")
		if err := os.WriteFile(in, []byte("updated"), 0600); err != nil {
			return err
		}
		if err := os.Link(in, filepath.Join(dir, "link")); err != nil {
			return err
		}
		// Inert data exercises both special bits without creating a privileged executable.
		if err := os.Chmod(in, os.ModeSetuid|os.ModeSetgid|0640); err != nil {
			return err
		}
		if err := os.Chmod(dir, os.ModeSetgid|0750); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "script"), nil, 0750); err != nil {
			return err
		}
		if err := os.Symlink("input", filepath.Join(dir, "sym")); err != nil {
			return err
		}
		data, err := os.ReadFile(original)
		if err != nil || string(data) != "old" {
			t.Fatal("published workspace changed during run", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	link, err := os.Stat(filepath.Join(src, "link"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(in, link) || in.Mode() != 0640 {
		t.Fatalf("published link or mode: %s", in.Mode())
	}
	info, err := os.Stat(src)
	if err != nil || info.Mode() != os.ModeDir|0750 {
		t.Fatalf("published directory: %v, %v", info, err)
	}
	script, err := os.Stat(filepath.Join(src, "script"))
	if err != nil || script.Mode() != 0750 {
		t.Fatalf("ordinary executable: %v, %v", script, err)
	}
	if s, err := os.Readlink(filepath.Join(src, "sym")); err != nil || s != "input" {
		t.Fatal(s, err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "old" {
		t.Fatal("changed external hard link", err)
	}
	for _, fail := range []string{"cancel", "error", "special-file"} {
		ctx, cancel := context.WithCancel(t.Context())
		err := job(ctx, src, func(dir string) error {
			if err := os.Remove(filepath.Join(dir, "input")); err != nil {
				return err
			}
			switch fail {
			case "cancel":
				cancel()
				return nil
			case "error":
				return errors.New("setup failed")
			default:
				return unix.Mkfifo(filepath.Join(dir, "fifo"), 0600)
			}
		})
		cancel()
		if err == nil {
			t.Fatalf("%s published incomplete results", fail)
		}
		if b, err := os.ReadFile(original); err != nil || string(b) != "updated" {
			t.Fatal("lost previous generation", err)
		}
	}
	err = WithJobWorkspace(t.Context(), src, taskDir, func(dir string) (bool, error) {
		return false, os.WriteFile(filepath.Join(dir, "input"), []byte("timed out"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != "updated" {
		t.Fatal("timeout published a partial workspace", err)
	}
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	mustReject := func(dir string) {
		t.Helper()
		if err := job(t.Context(), dir, func(string) error { t.Fatal("ran with unsafe workspace"); return nil }); err == nil {
			t.Fatal("accepted", dir)
		}
	}
	mustReject(alias)
	if err := os.Chmod(parent, 0755); err != nil {
		t.Fatal(err)
	}
	mustReject(src)
}
