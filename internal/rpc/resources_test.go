package rpc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hejw/likedocker/internal/policy"
)

func TestWorkspaceResourceObeysReadPolicyAcrossDirectoryNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("private", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := &policy.Policy{DenyRead: []string{"/workspace/private"}}
	list := func(path string) (Result, error) {
		return DirectoryTree(root, Request{Op: OpTree, Path: path}, p.PermitsRead)
	}
	result, err := list(".")
	if err != nil {
		t.Fatal(err)
	}
	var page TreePage
	if err = json.Unmarshal(result.Data, &page); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(page.Entries, []TreeEntry{{Name: "alias", Kind: "symlink"}}) {
		t.Fatal(page.Entries)
	}
	for _, path := range []string{"private", "alias"} {
		if _, err := list(path); err == nil {
			t.Errorf("listed protected directory through %q", path)
		}
	}
}
