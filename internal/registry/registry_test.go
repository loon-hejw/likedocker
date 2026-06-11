package registry

import (
	"archive/tar"
	"bytes"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/hejw/likedocker/internal/auth"
	"github.com/hejw/likedocker/internal/image"
)

func tarLayer(t *testing.T, files map[string]string) v1.Layer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, content := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0644, Size: int64(len(content))})
		_, _ = tw.Write([]byte(content))
	}
	tw.Close()
	l, err := tarball.LayerFromReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestPullExtractsLayers(t *testing.T) {
	srv := httptest.NewServer(registry.New())
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Host

	img, err := mutate.AppendLayers(empty.Image,
		tarLayer(t, map[string]string{"a.txt": "base\n"}),
		tarLayer(t, map[string]string{"b.txt": "top\n"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := name.ParseReference(host+"/test/img:v1", name.Insecure)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(ref, img); err != nil {
		t.Fatalf("push: %v", err)
	}

	store := image.NewStore(t.TempDir())
	pulled, err := Pull(store, host+"/test/img:v1", "", auth.Credentials{})
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(pulled.Layers) != 2 {
		t.Fatalf("got %d layers, want 2", len(pulled.Layers))
	}

	found := map[string]bool{}
	for _, d := range pulled.Layers {
		for _, fn := range []string{"a.txt", "b.txt"} {
			if _, err := os.Stat(filepath.Join(store.LayerPath(d), fn)); err == nil {
				found[fn] = true
			}
		}
	}
	if !found["a.txt"] || !found["b.txt"] {
		t.Errorf("missing extracted files: %+v", found)
	}

	m, err := store.ReadImageManifest("test/img", "v1")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if len(m.Layers) != 2 {
		t.Errorf("manifest layers = %d, want 2", len(m.Layers))
	}
}
