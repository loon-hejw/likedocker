package main

import (
	"strings"
	"testing"

	"github.com/hejw/likedocker/sandbox/internal/native"
)

func TestMacRequiresItsOwnRuntime(t *testing.T) {
	_, err := native.Open(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "runtime/sources.lock") {
		t.Fatalf("missing bundled runtime: %v", err)
	}
}
