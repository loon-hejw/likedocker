package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestParseNameservers(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "resolv.conf")
	writeFile(t, p, "# comment\nnameserver 10.0.0.1\nsearch example.com\nnameserver 10.0.0.2\n")
	ns := parseNameservers(p)
	if len(ns) != 2 || ns[0] != "10.0.0.1" || ns[1] != "10.0.0.2" {
		t.Errorf("parseNameservers = %v", ns)
	}
	if got := parseNameservers(filepath.Join(dir, "nope")); got != nil {
		t.Errorf("missing file should return nil, got %v", got)
	}
}

func TestAllLoopback(t *testing.T) {
	if !allLoopback([]string{"127.0.0.53", "127.0.0.1"}) {
		t.Error("expected all loopback")
	}
	if allLoopback([]string{"127.0.0.1", "10.0.0.1"}) {
		t.Error("mixed should be false")
	}
	if allLoopback(nil) {
		t.Error("empty should be false")
	}
}

func TestWriteHostsAndResolv(t *testing.T) {
	merged := t.TempDir()
	if err := writeHosts(merged, "172.18.0.2", "myhost"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(merged, "etc", "hosts"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "127.0.0.1") || !strings.Contains(s, "172.18.0.2\tmyhost") {
		t.Errorf("hosts content:\n%s", s)
	}
}
