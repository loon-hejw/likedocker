package local

import (
	"fmt"

	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/driver/native"
)

func useSystemStore() bool { return false }
func open(name string, o Options, root string) (driver.Backend, error) {
	if name != driver.Native {
		return nil, fmt.Errorf("driver %s requires Linux; use native on macOS", name)
	}
	m, err := o.Sessions(root)
	if err != nil {
		return nil, err
	}
	return native.New(m), nil
}
