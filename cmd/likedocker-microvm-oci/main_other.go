//go:build !linux

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "likedocker-microvm-oci requires Linux KVM")
	os.Exit(1)
}
