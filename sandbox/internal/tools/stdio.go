package tools

import (
	"bufio"
	"bytes"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// StdioTransport accepts JSON whitespace between a message and its line ending.
func StdioTransport(input io.ReadCloser, output io.WriteCloser) *mcp.IOTransport {
	lines := bufio.NewScanner(input)
	// Allow a frame of the SDK's maximum size plus its CRLF delimiter.
	lines.Buffer(nil, mcp.DefaultMaxLineLength+2)
	return &mcp.IOTransport{
		Reader: &stdioInput{Closer: input, lines: lines},
		Writer: output,
	}
}

type stdioInput struct {
	io.Closer
	lines   *bufio.Scanner
	pending []byte
}

func (r *stdioInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.pending) == 0 {
		if !r.lines.Scan() {
			if err := r.lines.Err(); err != nil {
				return 0, err
			}
			return 0, io.EOF
		}
		line := r.lines.Bytes()
		if len(line) > mcp.DefaultMaxLineLength {
			return 0, bufio.ErrTooLong
		}
		r.pending = append(bytes.TrimRight(line, " \t\r"), '\n')
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
