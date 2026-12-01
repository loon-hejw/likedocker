package process

import (
	"bytes"
	"io"
)

const MaxOutput = 64 << 10

type Capture struct {
	buf       bytes.Buffer
	limit     int
	stream    io.Writer
	Truncated bool
}

func (s *Capture) Write(p []byte) (int, error) {
	n := len(p)
	maxBytes := s.limit
	if maxBytes == 0 {
		maxBytes = MaxOutput
	}
	room := maxBytes - s.buf.Len()
	if n > room {
		p = p[:room]
		s.Truncated = true
	}
	if s.stream != nil && len(p) > 0 {
		if _, err := s.stream.Write(p); err != nil {
			return 0, err
		}
	}
	_, _ = s.buf.Write(p)
	return n, nil
}

func (s *Capture) String() string { return s.buf.String() }
