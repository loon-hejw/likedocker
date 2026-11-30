package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"

	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

const guestView = project.Slot("/var/lib/likedocker-project/view")

func prepareProject() (wire.Result, error) {
	if err := guestView.Adopt(wire.Workspace); err != nil {
		return wire.Result{}, err
	}
	_, err := guestView.Base()
	if errors.Is(err, os.ErrNotExist) {
		return wire.Result{Stdout: "new"}, nil
	}
	return wire.Result{Stdout: "attached"}, err
}

func projectFiles(w http.ResponseWriter, r *http.Request) {
	helper := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(r.Context(), "/proc/self/exe", args...)
		asUser(cmd)
		cmd.Stderr = os.Stderr
		return cmd
	}
	switch r.Method {
	case http.MethodGet:
		base, err := guestView.Base()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set(wire.BaseHeader, base)
		cmd := helper("project-export")
		cmd.Stdout = w
		if err = cmd.Run(); err != nil {
			// A partial tar stream must also fail the HTTP transport.
			panic(http.ErrAbortHandler)
		}
	case http.MethodPut:
		err := guestView.Replace(r.Header.Get(wire.BaseHeader), func(dir string) error {
			if err := os.Chown(dir, userID, userID); err != nil {
				return err
			}
			cmd := helper("project-stage", dir)
			cmd.Stdin = r.Body
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("stage guest workspace: %w", err)
			}
			return nil
		})
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
	default:
		http.Error(w, "expected GET or PUT", http.StatusMethodNotAllowed)
	}
}

func projectHelper(args []string) error {
	if os.Geteuid() != userID {
		return errors.New("project files require sandbox identity")
	}
	if len(args) == 1 && args[0] == "project-export" {
		return snapshot.PackFiltered(os.Stdout, wire.Workspace, project.FilesFormat, project.Private)
	}
	if len(args) == 2 && args[0] == "project-stage" {
		return project.Stage(os.Stdin, guestView.Work(), args[1])
	}
	return errors.New("invalid workspace file operation")
}
