// Package workspace publishes file-level changes from isolated sandbox sessions.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Ref struct {
	Tenant string `json:"tenant"`
	Owner  string `json:"owner"`
	Name   string `json:"workspace_id"`
}

func identifier(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (r Ref) Bind(uid int) (*Ref, error) {
	if r.Name == "" {
		if r.Tenant != "" || r.Owner != "" {
			return nil, errors.New("--tenant and --owner require --workspace")
		}
		return nil, nil
	}
	if r.Tenant == "" {
		r.Tenant = "local"
	}
	if r.Owner == "" {
		r.Owner = "uid-" + strconv.Itoa(uid)
	}
	if !identifier(r.Name) || !identifier(r.Tenant) || !identifier(r.Owner) {
		return nil, errors.New("workspace, tenant and owner must be nonempty UTF-8 identifiers without NUL")
	}
	return &r, nil
}

func (r Ref) Key() string {
	sum := sha256.Sum256([]byte(r.Tenant + "\x00" + r.Owner + "\x00" + r.Name))
	return hex.EncodeToString(sum[:])
}

func (r Ref) Namespace() (string, error) {
	if !identifier(r.Name) || !identifier(r.Tenant) || !identifier(r.Owner) {
		return "", fmt.Errorf("invalid workspace binding")
	}
	return path.Join("projects-v1", r.Key()), nil
}
