package microvm

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/hejw/likedocker/internal/rpc"
)

func TestToolDrainCancelsOnlyAfterDeadline(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tools := new(toolServer)
	entered, exited := make(chan struct{}), make(chan struct{})
	tools.server = rpc.Serve(l, tools.handler(func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		close(entered)
		defer close(exited)
		<-ctx.Done()
		return rpc.Result{}, ctx.Err()
	}), nil)
	defer tools.close()
	client := rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
	})
	complete := make(chan struct{})
	go func() { defer close(complete); client.Call(t.Context(), rpc.Request{Op: rpc.OpHealth}) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("tool did not start")
	}
	if err := tools.drain(20 * time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain: %v", err)
	}
	tools.close()
	select {
	case <-exited:
	default:
		t.Fatal("tool still running after close")
	}
	<-complete
}
