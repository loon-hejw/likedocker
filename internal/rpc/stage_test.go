package rpc

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The producer cannot exit until its first log reaches the consumer.
func TestStageStreamsBeforeExit(t *testing.T) {
	first := make(chan struct{})
	srv := httptest.NewServer(StageHandler{Run: func(ctx context.Context, c StageCommand, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "first"); err != nil {
			return -1, err
		}
		select {
		case <-first:
		case <-ctx.Done():
			return -1, ctx.Err()
		}
		_, err := io.WriteString(stderr, "last")
		return 17, err
	}})
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	delivered := make(chan error, 1)
	go func() {
		b := make([]byte, len("first"))
		_, err := io.ReadFull(r, b)
		if string(b) != "first" && err == nil {
			err = errors.New("unexpected first log")
		}
		delivered <- err
		close(first)
	}()
	var stderr strings.Builder
	code, err := (StageClient{HTTP: srv.Client(), URL: srv.URL}).Run(ctx, StageCommand{Args: []string{"test"}}, "", w, &stderr)
	if err != nil || code != 17 || stderr.String() != "last" {
		t.Fatalf("code=%d stderr=%q err=%v", code, stderr.String(), err)
	}
	if err := <-delivered; err != nil {
		t.Fatal(err)
	}
}
