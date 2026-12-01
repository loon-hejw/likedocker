package tools

import (
	"io"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

func TestStdioPastedFrames(t *testing.T) {
	const initParams = `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"terminal-check","version":"1"}}`
	const init = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` + initParams + `}`
	// File contents can exceed bufio.Scanner's default limit and end in spaces.
	params := `{"name":"write_file","arguments":{"path":"out","text":"` + strings.Repeat("x", 70<<10) + `  "}}`
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":` + params + `}`
	stream := init + " \n" + call + " \t\r\n" + init + " extra\n"
	transport := StdioTransport(io.NopCloser(strings.NewReader(stream)), nil)
	conn, err := transport.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	for _, want := range []string{initParams, params} {
		msg, err := conn.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		req, ok := msg.(*jsonrpc.Request)
		if !ok || string(req.Params) != want {
			t.Fatal("request parameters changed while reading a padded frame")
		}
	}
	if _, err := conn.Read(t.Context()); err == nil {
		t.Fatal("accepted non-whitespace after a JSON message")
	}
}
