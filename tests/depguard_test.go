package tests

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func dependencies(t *testing.T, platform, arch, pkg string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-mod=readonly", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", pkg)
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		if failure, ok := err.(*exec.ExitError); ok {
			t.Log(string(failure.Stderr))
		}
		t.Fatalf("go list %s: %v", pkg, err)
	}
	return strings.Fields(string(out))
}

func TestBinaryDependencyBoundaries(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		for _, role := range []string{"likedocker-guest", "likedocker-proxy"} {
			t.Run(arch+"/"+role, func(t *testing.T) {
				for _, dep := range dependencies(t, "linux", arch, "./cmd/"+role) {
					for _, module := range []string{
						"github.com/Microsoft/hcsshim", "github.com/aws/aws-sdk-go-v2", "github.com/lib/pq", "github.com/spf13/cobra",
						"github.com/google/go-containerregistry", "github.com/modelcontextprotocol/go-sdk",
					} {
						if dep == module || strings.HasPrefix(dep, module+"/") {
							t.Errorf("unexpected dependency %s", dep)
						}
					}
				}
			})
		}
	}
}

func TestCoreDependencyBoundaries(t *testing.T) {
	for _, platform := range []string{"linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			t.Run(platform+"/"+arch, func(t *testing.T) {
				for _, dep := range dependencies(t, platform, arch, "./internal/core/...") {
					if !strings.HasPrefix(dep, "github.com/hejw/likedocker/internal/core/") && !strings.HasPrefix(dep, "golang.org/x/sys/") {
						t.Errorf("unexpected core dependency %s", dep)
					}
				}
			})
		}
	}
}
