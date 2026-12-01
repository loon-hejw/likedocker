package netutil

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPrivateSocketAndEgressEnvironment(t *testing.T) {
	// Unix socket names are length-limited on both supported systems.
	dir, err := os.MkdirTemp("/tmp", "lk-net-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "api")
	l, err := PrivateListener(path, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
	if _, err = ToolsSocket("not-an-id"); err == nil {
		t.Fatal("accepted invalid socket ID")
	}
	env := ProxyEnv([]string{"APP=keep", "HTTP_PROXY=caller", "No_Proxy=caller", "ALL_PROXY=caller"}, "http://127.0.0.1:3128")
	if strings.Contains(strings.Join(env, " "), "caller") || !slices.Contains(env, "APP=keep") || !slices.Contains(env, "HTTPS_PROXY=http://127.0.0.1:3128") {
		t.Fatal(env)
	}
}
