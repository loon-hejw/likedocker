// Package auth manages registry credentials stored in ~/.likedocker/config.json
// and resolves the effective credentials for a pull.
package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Credentials is a username/password pair. Empty means anonymous.
type Credentials struct {
	Username string
	Password string
}

func (c Credentials) IsEmpty() bool { return c.Username == "" && c.Password == "" }

type authEntry struct {
	Auth string `json:"auth"` // base64(user:pass)
}

type configFile struct {
	Auths map[string]authEntry `json:"auths"`
}

// DefaultPath returns ~/.likedocker/config.json.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/root"
	}
	return filepath.Join(home, ".likedocker", "config.json")
}

func load(path string) (configFile, error) {
	cf := configFile{Auths: map[string]authEntry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cf, nil
		}
		return cf, err
	}
	if err := json.Unmarshal(data, &cf); err != nil {
		return cf, fmt.Errorf("parse %s: %w", path, err)
	}
	if cf.Auths == nil {
		cf.Auths = map[string]authEntry{}
	}
	return cf, nil
}

// Save stores creds for registry into the config file (0600).
func Save(path, registry string, creds Credentials) error {
	cf, err := load(path)
	if err != nil {
		return err
	}
	enc := base64.StdEncoding.EncodeToString([]byte(creds.Username + ":" + creds.Password))
	cf.Auths[registry] = authEntry{Auth: enc}
	return write(path, cf)
}

// Remove deletes stored creds for registry.
func Remove(path, registry string) error {
	cf, err := load(path)
	if err != nil {
		return err
	}
	delete(cf.Auths, registry)
	return write(path, cf)
}

func write(path string, cf configFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

// Resolve returns the effective credentials for registry. Precedence:
// non-empty flag override > env (LIKEDOCKER_REGISTRY_USER/PASS) > config file >
// anonymous. env is injected for testability; pass nil to read os.Getenv.
func Resolve(path, registry string, override Credentials, env map[string]string) Credentials {
	if !override.IsEmpty() {
		return override
	}
	get := func(k string) string {
		if env != nil {
			return env[k]
		}
		return os.Getenv(k)
	}
	if u := get("LIKEDOCKER_REGISTRY_USER"); u != "" {
		return Credentials{Username: u, Password: get("LIKEDOCKER_REGISTRY_PASS")}
	}
	cf, err := load(path)
	if err != nil {
		return Credentials{}
	}
	if e, ok := cf.Auths[registry]; ok {
		if dec, err := base64.StdEncoding.DecodeString(e.Auth); err == nil {
			if i := strings.IndexByte(string(dec), ':'); i >= 0 {
				return Credentials{Username: string(dec[:i]), Password: string(dec[i+1:])}
			}
		}
	}
	return Credentials{}
}
