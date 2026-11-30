// Package project publishes file-level changes from isolated sandbox sessions.
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hejw/likedocker/sandbox/internal/snapshot"
)

type Ref struct {
	Tenant string `json:"tenant"`
	Owner  string `json:"owner"`
	Name   string `json:"workspace_id"`
}

func (r *Ref) Flags(fs *flag.FlagSet) {
	fs.StringVar(&r.Name, "workspace", "", "persistent project workspace ID")
	fs.StringVar(&r.Tenant, "tenant", "", "tenant from the trusted calling application")
	fs.StringVar(&r.Owner, "owner", "", "user from the trusted calling application")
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

func (r Ref) Storage(p snapshot.Profile) (snapshot.Profile, error) {
	if !identifier(r.Name) || !identifier(r.Tenant) || !identifier(r.Owner) {
		return p, fmt.Errorf("invalid workspace binding")
	}
	return p.Under(path.Join("projects-v1", r.Key()))
}
