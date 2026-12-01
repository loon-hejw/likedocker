package workspace

import (
	"context"
	"io"
	"os"
)

type Head struct{ Revision, ETag string }

type Revisions interface {
	Head(context.Context) (Head, error)
	Advance(context.Context, Head, string) (bool, error)
	Upload(context.Context, string, *os.File) error
	Download(context.Context, string) (io.ReadCloser, error)
	DiscardRevision(context.Context, string) error
}

type Change struct {
	Save     bool
	Revision string
	Resolve  []string
}

type Report struct {
	Status    string   `json:"status"`
	Base      string   `json:"base_revision"`
	Revision  string   `json:"revision"`
	Conflicts []string `json:"conflicts,omitempty"`
}

func (r *Report) Rejected() bool {
	return r.Status == "conflict" || r.Status == "stale_revision"
}
