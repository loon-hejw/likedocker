package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/driver/local"
)

func TestSandboxFlagsBeforeOpeningBackend(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"run", "--bogus"}, {"--driver", "microvm", "--bogus"}} {
		var diagnostics bytes.Buffer
		opts := local.Options{VMConfig: filepath.Join(t.TempDir(), "missing.json")}
		err := sandboxDispatch(t.Context(), args, opts, driver.JobIO{Stderr: &diagnostics})
		if err == nil || !strings.Contains(err.Error(), "bogus") {
			t.Fatalf("%v: %v", args, err)
		}
		if args[0] == "run" && !strings.Contains(diagnostics.String(), "bogus") {
			t.Fatalf("missing diagnostic in command stderr: %q", diagnostics.String())
		}
	}
}
