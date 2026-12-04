package image

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveRoundtripRetainsOCIConfigAndLayers(t *testing.T) {
	src := NewStore(t.TempDir())
	var payload bytes.Buffer
	w := tar.NewWriter(&payload)
	err := w.WriteHeader(&tar.Header{Name: "hello", Typeflag: tar.TypeReg, Mode: 0750, Uid: 15, Gid: 24, Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("ok"))
	w.Close()
	id, err := src.StoreLayer(&payload)
	if err != nil {
		t.Fatal(err)
	}
	m := ImageManifest{Name: "sample", Tag: "one", Platform: "linux/arm64", Layers: []string{id}, RawConfig: []byte(`{"os":"linux","architecture":"arm64","config":{"User":"15:24","WorkingDir":"/work","Cmd":["/hello"],"Labels":{"org.example":"sample"}}}`)}
	if err := src.WriteImageManifest(m); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := src.SaveArchive(t.Context(), "sample:one", &data); err != nil {
		t.Fatal(err)
	}
	dst := NewStore(t.TempDir())
	record, err := dst.LoadArchive(context.Background(), bytes.NewReader(data.Bytes()), "restored:one", "linux/arm64")
	if err != nil {
		t.Fatal(err)
	}
	if record.WorkingDir != "/work" || len(record.Cmd) != 1 || record.Cmd[0] != "/hello" {
		t.Fatal(record)
	}
	var cfg struct {
		Config struct {
			User   string
			Labels map[string]string
		}
	}
	if err := json.Unmarshal(record.RawConfig, &cfg); err != nil || cfg.Config.User != "15:24" || cfg.Config.Labels["org.example"] != "sample" {
		t.Fatal(cfg, err)
	}
	view, err := dst.View(t.Context(), record)
	if err != nil {
		t.Fatal(err)
	}
	file := view.Files["hello"]
	if file.UID != 15 || file.GID != 24 || file.Mode != 0750 {
		t.Fatal(file)
	}
	f, err := file.OpenRegular()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := io.ReadAll(f)
	if err != nil || string(s) != "ok" {
		t.Fatal(string(s), err)
	}
	corrupt := bytes.Clone(data.Bytes())
	pos := bytes.Index(corrupt, []byte("ok"))
	if pos < 0 {
		t.Fatal("missing layer payload")
	}
	corrupt[pos] ^= 1
	if _, err = dst.LoadArchive(t.Context(), bytes.NewReader(corrupt), "bad:one", "linux/arm64"); err == nil {
		t.Fatal("published a corrupt blob")
	}
	if _, err = os.Stat(filepath.Join(dst.Root, "images", "bad")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
