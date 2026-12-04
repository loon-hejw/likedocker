// Command prepare downloads a public image into an offline OCI layout,
// converting layers to eStargz for repeatable full-versus-range measurements.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/containerd/stargz-snapshotter/estargz"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

func convert(src, dir, arch string) (err error) {
	ref, err := name.ParseReference(src)
	if err != nil {
		return err
	}
	img, err := remote.Image(ref, remote.WithAuthFromKeychain(authn.DefaultKeychain), remote.WithPlatform(v1.Platform{OS: "linux", Architecture: arch}), remote.WithContext(context.Background()))
	if err != nil {
		return err
	}
	cfg, err := img.ConfigFile()
	if err != nil {
		return err
	}
	if cfg.Architecture != arch {
		return fmt.Errorf("source is %s, expected %s", cfg.Architecture, arch)
	}
	layers, err := img.Layers()
	if err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(dir)
		}
	}()
	dst, err := layout.Write(dir, empty.Index)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".convert-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	root := mutate.MediaType(empty.Image, types.OCIManifestSchema1)
	var diffs []v1.Hash
	var network, total int64
	for i, l := range layers {
		f, err := os.CreateTemp(work, "input-")
		if err != nil {
			return err
		}
		rc, err := l.Compressed()
		if err != nil {
			f.Close()
			return err
		}
		n, err := io.Copy(f, rc)
		network += n
		if err = errors.Join(err, rc.Close()); err != nil {
			f.Close()
			return err
		}
		blob, err := estargz.Build(io.NewSectionReader(f, 0, n), estargz.WithChunkSize(256<<10))
		if err != nil {
			f.Close()
			return err
		}
		output := filepath.Join(work, fmt.Sprintf("layer-%d.gz", i))
		to, err := os.Create(output)
		if err != nil {
			blob.Close()
			f.Close()
			return err
		}
		_, err = io.Copy(to, blob)
		if err = errors.Join(err, to.Close(), blob.Close(), f.Close()); err != nil {
			return err
		}
		if err = os.Remove(f.Name()); err != nil {
			return err
		}
		layer, err := tarball.LayerFromFile(output, tarball.WithMediaType(types.OCILayer))
		if err != nil {
			return err
		}
		root, err = mutate.Append(root, mutate.Addendum{Layer: layer, MediaType: types.OCILayer, Annotations: map[string]string{"containerd.io/snapshot/stargz/toc.digest": blob.TOCDigest().String()}})
		if err != nil {
			return err
		}
		diff, err := v1.NewHash(blob.DiffID().String())
		if err != nil {
			return err
		}
		diffs = append(diffs, diff)
		raw, err := l.Uncompressed()
		if err != nil {
			return err
		}
		size, err := io.Copy(io.Discard, raw)
		if err = errors.Join(err, raw.Close()); err != nil {
			return err
		}
		total += size
	}
	cfg.RootFS.DiffIDs = diffs
	root, err = mutate.ConfigFile(root, cfg)
	if err != nil {
		return err
	}
	if err = dst.AppendImage(root, layout.WithPlatform(v1.Platform{OS: "linux", Architecture: arch})); err != nil {
		return err
	}
	digest, err := img.Digest()
	if err != nil {
		return err
	}
	prepared, err := root.Digest()
	if err != nil {
		return err
	}
	published = true
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"source": src, "digest": digest.String(), "estargz_digest": prepared.String(), "arch": arch, "source_compressed_bytes": network, "source_uncompressed_bytes": total})
}

var sha = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func serve(dir, addr string) error {
	ip, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(ip).IsLoopback() {
		return errors.New("test registry must listen on loopback")
	}
	p, err := layout.FromPath(dir)
	if err != nil {
		return err
	}
	index, err := p.ImageIndex()
	if err != nil {
		return err
	}
	im, err := index.IndexManifest()
	if err != nil {
		return err
	}
	if len(im.Manifests) != 1 {
		return errors.New("expected one prepared platform")
	}
	desc := im.Manifests[0]
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" && r.Method != "GET" {
			http.Error(w, "read only", 405)
			return
		}
		if r.URL.Path == "/v2/" {
			w.WriteHeader(200)
			return
		}
		var digest string
		if tag, ok := strings.CutPrefix(r.URL.Path, "/v2/ml/model/manifests/"); ok && (tag == "test" || tag == desc.Digest.String()) {
			digest = desc.Digest.String()
			w.Header().Set("Content-Type", string(desc.MediaType))
		} else if id, ok := strings.CutPrefix(r.URL.Path, "/v2/ml/model/blobs/"); ok && sha.MatchString(id) {
			digest = id
		} else {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest)
		http.ServeFile(w, r, filepath.Join(dir, "blobs", "sha256", strings.TrimPrefix(digest, "sha256:")))
	})
	srv := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}
func main() {
	image := flag.String("image", "", "public OCI source")
	dir := flag.String("layout", "", "private OCI layout directory")
	arch := flag.String("arch", "arm64", "source architecture")
	addr := flag.String("serve", "", "serve existing layout on loopback host:port")
	flag.Parse()
	var err error
	if *dir == "" {
		err = errors.New("expected -layout")
	} else if *addr != "" {
		err = serve(*dir, *addr)
	} else if *image != "" {
		err = convert(*image, *dir, *arch)
	} else {
		err = errors.New("expected -image or -serve")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
