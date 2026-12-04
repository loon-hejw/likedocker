package image

import (
	"io"
	"path/filepath"
)

// LayerProvider supplies the metadata and random-access contents of one immutable OCI layer.
type LayerProvider interface {
	Entries() (map[string]Member, error)
	Open(name string) (LayerFile, error)
}
type LayerFile interface {
	io.ReaderAt
	io.Closer
}

type localLayer struct {
	store *Store
	id    string
}

func (s *Store) Layer(id string) LayerProvider           { return localLayer{s, id} }
func (l localLayer) Entries() (map[string]Member, error) { return l.store.layerMembers(l.id) }
func (l localLayer) Open(name string) (LayerFile, error) {
	root := l.store.LayerPath(l.id)
	return (Member{Source: filepath.Join(root, name), layerRoot: root}).OpenRegular()
}

// MergeProviders applies the same whiteouts, opaque directories and hard links
// as eager images. Each returned member identifies its provider and source path.
func MergeProviders(layers []LayerProvider) (map[string]Member, error) {
	v := View{Files: map[string]Member{}}
	for i, l := range layers {
		members, err := l.Entries()
		if err != nil {
			return nil, err
		}
		for name, m := range members {
			m.Provider = i
			members[name] = m
		}
		if err := v.applyLayer("", members); err != nil {
			return nil, err
		}
	}
	return v.Files, nil
}
