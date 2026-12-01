package filetree

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// PublishBranches publishes preassigned IDs after the complete group was
// copied from one checkpoint. A retried publish finishes the pending renames.
func PublishBranches(root, parent string, children []string, check func(string) (bool, error), prepare func(string) error) error {
	stage := filepath.Join(root, parent, ".fork-"+children[0])
	ready := filepath.Join(stage, "ready")
	inventory := strings.Join(children, "\n")
	found := 0
	for _, child := range children {
		ok, err := check(child)
		if err != nil {
			return err
		}
		if ok {
			found++
		}
	}
	if found == len(children) {
		return RemoveTree(stage)
	}
	data, err := os.ReadFile(ready)
	if errors.Is(err, fs.ErrNotExist) {
		if found != 0 {
			return errors.New("incomplete fork has no checkpoint")
		}
		if err = RemoveTree(stage); err != nil {
			return err
		}
		if err = os.Mkdir(stage, 0700); err != nil {
			return err
		}
		if err = prepare(stage); err != nil {
			return errors.Join(err, RemoveTree(stage))
		}
		if err = os.WriteFile(ready, []byte(inventory), 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if string(data) != inventory {
		return errors.New("fork retry differs from its checkpoint")
	}
	for _, child := range children {
		from := filepath.Join(stage, child)
		if _, err = os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			ok, err := check(child)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("fork checkpoint missing child %s", child)
			}
			continue
		}
		if err != nil {
			return err
		}
		if err = os.Rename(from, filepath.Join(root, child)); err != nil {
			return err
		}
	}
	return RemoveTree(stage)
}
