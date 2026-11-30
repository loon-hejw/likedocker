package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceRoundTrip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	tree := filepath.Join(src, "tools")
	if err := os.Mkdir(tree, 0750); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(tree, "hello")
	if err := os.WriteFile(script, []byte("hello"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("tools/hello", filepath.Join(src, "entry")); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(1700000000, 0)
	for _, p := range []string{tree, script} {
		if err := os.Chmod(p, 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	var archive bytes.Buffer
	if err := Pack(&archive, src, "task/runtime"); err != nil {
		t.Fatal(err)
	}
	if err := Unpack(bytes.NewReader(archive.Bytes()), dst, "task/runtime"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"tools", "tools/hello"} {
		st, err := os.Stat(filepath.Join(dst, p))
		if err != nil || st.Mode().Perm() != 0750 || !st.ModTime().Equal(mtime) {
			t.Fatalf("restored %s: %v, %v", p, st, err)
		}
	}
	link, err := os.Readlink(filepath.Join(dst, "entry"))
	if err != nil || link != "tools/hello" {
		t.Fatalf("restored link %q: %v", link, err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "entry"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("restored file %q: %v", data, err)
	}
	if err := Unpack(bytes.NewReader(archive.Bytes()), t.TempDir(), "task/updated"); err == nil {
		t.Fatal("restored incompatible runtime")
	}
	if err := Unpack(bytes.NewReader(archive.Bytes()[:archive.Len()-2]), t.TempDir(), "task/runtime"); err == nil {
		t.Fatal("accepted interrupted transfer")
	}
}

func TestRejectInvalidArchiveEntries(t *testing.T) {
	for _, header := range []tar.Header{
		{Name: "workspace/../outside", Typeflag: tar.TypeReg},
		{Name: "workspace/link", Typeflag: tar.TypeSymlink, Linkname: "../outside"},
		{Name: "workspace/device", Typeflag: tar.TypeFifo},
	} {
		t.Run(header.Name, func(t *testing.T) {
			var data bytes.Buffer
			gz := gzip.NewWriter(&data)
			tw := tar.NewWriter(gz)
			if err := tw.WriteHeader(&tar.Header{Name: "runtime", Size: 2}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(tw, "v1"); err != nil {
				t.Fatal(err)
			}
			if err := tw.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			if err := Unpack(&data, t.TempDir(), "v1"); err == nil {
				t.Fatal("accepted invalid archive entry")
			}
		})
	}
}
