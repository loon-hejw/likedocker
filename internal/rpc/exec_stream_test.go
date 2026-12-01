package rpc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamToolClosesAdmissionAndEmitsOneTerminalFrame(t *testing.T) {
	for _, emit := range []bool{false, true} {
		w := httptest.NewRecorder()
		var late io.Writer
		failure := errors.New("interrupted")
		err := StreamTool(t.Context(), w, func(_ context.Context, stdout, stderr io.Writer) (Result, error) {
			late = stdout
			if emit {
				if _, err := io.WriteString(stdout, "hi"); err != nil {
					t.Fatal(err)
				}
			}
			return Result{}, failure
		})
		if _, e := io.WriteString(late, "late"); !errors.Is(e, io.ErrClosedPipe) {
			t.Fatal(e)
		}
		if !emit {
			if !errors.Is(err, failure) || w.Body.Len() != 0 {
				t.Fatal(err, w.Body)
			}
			continue
		}
		var res Result
		if err != nil || ReadExecStream(w.Body, io.Discard, io.Discard, &res) != nil || !res.OutcomeUnknown || res.Error != failure.Error() {
			t.Fatal(err, res)
		}
	}
}

type brokenStream struct{ *httptest.ResponseRecorder }

func (w brokenStream) Write(b []byte) (int, error) {
	n, _ := w.ResponseRecorder.Write(b[:1])
	return n, io.ErrClosedPipe
}

func TestStreamToolAbortsCommittedResponseOnWriteError(t *testing.T) {
	w := brokenStream{httptest.NewRecorder()}
	defer func() {
		if r := recover(); r != http.ErrAbortHandler || strings.Contains(w.Body.String(), "error") {
			t.Fatalf("abort=%v body=%s", r, w.Body)
		}
	}()
	_ = StreamTool(t.Context(), w, func(context.Context, io.Writer, io.Writer) (Result, error) { return Result{}, nil })
}
