package filetree

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
)

// ArchiveUsage bounds snapshot bytes (wire or expanded, whichever is larger)
// and distinct filesystem entries, including implicit parent directories.
type ArchiveUsage struct{ Bytes, Paths int64 }

func MeasureArchive(r io.Reader) (ArchiveUsage, error) {
	var usage ArchiveUsage
	wire := &archiveBudget{r, DefaultArchiveBytes}
	gz, err := gzip.NewReader(wire)
	if err != nil {
		return usage, err
	}
	defer gz.Close()
	expanded := &archiveBudget{gz, DefaultArchiveBytes}
	tr := tar.NewReader(expanded)
	paths := map[string]bool{}
	var entries, logical int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return usage, err
		}
		entries++
		if entries > MaxArchiveEntries+1 || h.Size > DefaultArchiveBytes-logical {
			return usage, ErrArchiveLimit
		}
		logical += h.Size
		if entries == 1 && h.Name == "runtime" {
			continue
		}
		name, ok := strings.CutPrefix(h.Name, "workspace/")
		if !ok || !fs.ValidPath(name) || len(name) > 4095 {
			return usage, ErrArchiveLimit
		}
		for p := name; p != "." && !paths[p]; p = path.Dir(p) {
			if len(paths) >= MaxArchiveEntries {
				return usage, ErrArchiveLimit
			}
			paths[p] = true
		}
	}
	if _, err = io.Copy(io.Discard, expanded); err != nil {
		return usage, err
	}
	usage.Bytes = max(DefaultArchiveBytes-wire.left, DefaultArchiveBytes-expanded.left, logical)
	usage.Paths = int64(len(paths))
	return usage, nil
}
