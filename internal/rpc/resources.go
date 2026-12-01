package rpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hejw/likedocker/internal/core/id"
	"github.com/hejw/likedocker/internal/core/safefs"
	"golang.org/x/sys/unix"
)

const (
	OpTree = "workspace_tree"
	OpLogs = "execution_logs"
	OpLog  = "execution_log"
)

func (r Request) ReadOnly() bool {
	return r.Op == OpRead || r.Op == OpTree || r.Op == OpLog || r.Op == OpLogs
}

type TreeEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type TreePage struct {
	Entries []TreeEntry `json:"entries"`
	Next    string      `json:"next,omitempty"`
}

// DirectoryTree traverses only physical directories below the workspace.
// A symlink is visible as a link but may not act as a second directory name.
func DirectoryTree(root *os.Root, r Request, permit func(string) bool) (Result, error) {
	if err := r.ValidateTool(); err != nil {
		return Result{}, err
	}
	if permit != nil && !permit(path.Join(Workspace, r.Path)) {
		return Result{}, os.ErrPermission
	}
	dir, err := root.Open(".")
	if err != nil {
		return Result{}, err
	}
	for _, part := range strings.Split(r.Path, "/") {
		fd, e := unix.Openat(int(dir.Fd()), part, unix.O_NOFOLLOW|unix.O_DIRECTORY|unix.O_RDONLY|unix.O_CLOEXEC, 0)
		dir.Close()
		if e != nil {
			return Result{}, e
		}
		dir = os.NewFile(uintptr(fd), part)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return Result{}, err
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	page := TreePage{Entries: []TreeEntry{}}
	for _, e := range entries {
		if e.Name() <= r.Cursor || permit != nil && !permit(path.Join(Workspace, r.Path, e.Name())) {
			continue
		}
		if len(page.Entries) == 256 {
			page.Next = page.Entries[len(page.Entries)-1].Name
			break
		}
		kind := "file"
		if e.IsDir() {
			kind = "directory"
		} else if e.Type()&os.ModeSymlink != 0 {
			kind = "symlink"
		}
		page.Entries = append(page.Entries, TreeEntry{Name: e.Name(), Kind: kind})
	}
	b, err := json.Marshal(page)
	return Result{Data: b}, err
}

// RecordExec stores the same bounded output that the caller is allowed to see.
// Its parent is operator-owned, outside the sandbox's writable workspace.
func RecordExec(taskDir string, run func() (Result, error)) (Result, error) {
	key, err := id.New()
	if err != nil {
		return Result{}, err
	}
	dir := filepath.Join(taskDir, "exec-logs")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return Result{}, err
	}
	res, err := run()
	if err != nil {
		return res, err
	}
	res.ExecutionID = key
	if err = safefs.WriteJSON(dir, key+".json", res); err != nil {
		return res, fmt.Errorf("command completed, saving log: %w", err)
	}
	return res, nil
}

type LogEntry struct {
	ID       string    `json:"id"`
	Finished time.Time `json:"finished_at"`
}

func ExecutionLogs(taskDir string, r Request) (Result, error) {
	if err := r.ValidateTool(); err != nil {
		return Result{}, err
	}
	dir := filepath.Join(taskDir, "exec-logs")
	if r.Op == OpLog {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return Result{}, err
		}
		defer root.Close()
		b, err := safefs.ReadFile(root, r.Path+".json")
		return Result{Data: b}, err
	}
	items, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}
	type page struct {
		Entries []LogEntry `json:"entries"`
		Next    string     `json:"next,omitempty"`
	}
	out := page{Entries: []LogEntry{}}
	for _, item := range items {
		key, ok := strings.CutSuffix(item.Name(), ".json")
		if !ok || !id.Valid(key) || key <= r.Cursor {
			continue
		}
		if len(out.Entries) == 256 {
			out.Next = out.Entries[len(out.Entries)-1].ID
			break
		}
		st, err := item.Info()
		if err != nil {
			return Result{}, err
		}
		out.Entries = append(out.Entries, LogEntry{key, st.ModTime().UTC()})
	}
	b, err := json.Marshal(out)
	return Result{Data: b}, err
}
