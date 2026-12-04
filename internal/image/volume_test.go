package image

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func makeTarLayer(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range entries {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0644,
			Size:     int64(len(body)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareImageVolumeSharedAndWhiteout(t *testing.T) {
	s := NewStore(t.TempDir())
	raw1 := makeTarLayer(t, map[string]string{
		"weights/model.bin": "v1",
		"weights/old.bin":   "drop",
	})
	raw2 := makeTarLayer(t, map[string]string{
		"weights/.wh.old.bin": "",
		"weights/model.bin":   "v2-updated",
	})
	h1 := sha256.Sum256(raw1)
	h2 := sha256.Sum256(raw2)
	l1 := "sha256:" + hex.EncodeToString(h1[:])
	l2 := "sha256:" + hex.EncodeToString(h2[:])
	if err := s.IndexLayer(l1, bytes.NewReader(raw1)); err != nil {
		t.Fatal(err)
	}
	if err := s.IndexLayer(l2, bytes.NewReader(raw2)); err != nil {
		t.Fatal(err)
	}
	manifest := ImageManifest{Layers: []string{l1, l2}}
	volA, err := PrepareImageVolume(t.Context(), s, manifest)
	if err != nil {
		t.Fatal(err)
	}
	volB, err := PrepareImageVolume(t.Context(), s, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if volA.Key == "" || volA.Key != volB.Key || len(volA.Lowers) != 2 {
		t.Fatalf("unexpected volume keys/lowers: A=%+v B=%+v", volA, volB)
	}
	if _, exists := volA.View.Files["weights/old.bin"]; exists {
		t.Fatal("whiteout file remained visible in image volume")
	}
	if volA.View.Files["weights/model.bin"].Size != int64(len("v2-updated")) {
		t.Fatalf("unexpected model.bin size: %+v", volA.View.Files["weights/model.bin"])
	}
}
