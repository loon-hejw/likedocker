package wire

import "bytes"

type Capture struct {
	buf       bytes.Buffer
	Truncated bool
}

func (s *Capture) Write(p []byte) (int, error) {
	n := len(p)
	room := MaxOutput - s.buf.Len()
	if n > room {
		p = p[:room]
		s.Truncated = true
	}
	_, _ = s.buf.Write(p)
	return n, nil
}
func (s *Capture) String() string { return s.buf.String() }
