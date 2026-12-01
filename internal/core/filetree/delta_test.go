package filetree

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"testing"
)

func TestReceiveRejectsPartialArchiveAndTrimsPreviousBlobs(t *testing.T) {
	store := BlobStore(t.TempDir())
	archive := func(value string) (ManifestEntry, []byte) {
		e := ManifestEntry{Path: "file", Kind: "file", Mode: 0600, Size: int64(len(value)), Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(value)))}
		var b bytes.Buffer
		err := WriteDelta(&b, Manifest{e}, map[string]bool{e.Digest: true}, func(ManifestEntry) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewBufferString(value)), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return e, b.Bytes()
	}
	old, first := archive("first")
	newer, second := archive("second")
	if _, err := store.Receive(bytes.NewReader(first), 1<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Receive(bytes.NewReader(second[:len(second)-3]), 1<<20); err == nil {
		t.Fatal("accepted incomplete gzip trailer")
	}
	if has, err := store.Has(newer); err != nil || has {
		t.Fatal("partial upload published", err)
	}
	m, err := store.Receive(bytes.NewReader(second), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Trim(newer.Size, m); err != nil {
		t.Fatal(err)
	}
	if has, err := store.Has(old); err != nil || has {
		t.Fatal("old content retained over budget", err)
	}
	if has, err := store.Has(newer); err != nil || !has {
		t.Fatal("current content missing", err)
	}
	if entries, err := os.ReadDir(string(store)); err != nil || len(entries) != 1 {
		t.Fatal("temporary files retained", entries, err)
	}
}
