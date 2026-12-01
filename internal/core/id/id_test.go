package id

import (
	"encoding/hex"
	"testing"
)

func TestGeneratedIDFormats(t *testing.T) {
	seen := map[string]bool{}
	for range 64 {
		v, err := New()
		if err != nil || !Valid(v) || len(v) != 24 || seen[v] {
			t.Fatal(v, err)
		}
		seen[v] = true
	}
	short, err := NewShort()
	if err != nil || len(short) != 12 {
		t.Fatal(short, err)
	}
	if _, err = hex.DecodeString(short); err != nil {
		t.Fatal(err)
	}
	if Valid("../" + short) {
		t.Fatal("invalid task path")
	}
}
