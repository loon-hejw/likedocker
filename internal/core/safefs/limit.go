package safefs

import (
	"fmt"
	"io"
)

const MaxFile = 8 << 20

func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(b)) > max {
		return nil, fmt.Errorf("data exceeds %d bytes", max)
	}
	return b, err
}
