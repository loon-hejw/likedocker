package safefs

import (
	"os"
	"strconv"
)

func descriptorPath(f *os.File) (string, error) {
	return os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
}
