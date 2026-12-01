package process

import (
	"slices"
	"testing"
)

func TestAppendImageEnvSkipsInvalidKeys(t *testing.T) {
	t.Setenv("HOST_ONLY", "host value")
	got := AppendImageEnv([]string{"PATH=/bin"}, []string{"HOST_ONLY", "=value", "EMPTY=", "PATH", "PAIR=a=b"})
	want := []string{"PATH=/bin", "EMPTY=", "PAIR=a=b"}
	if !slices.Equal(got, want) {
		t.Fatalf("image environment = %q, want %q", got, want)
	}
}
