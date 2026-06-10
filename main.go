package main

import (
	"fmt"
	"os"

	"github.com/hejw/likedocker/cmd"
	"github.com/hejw/likedocker/internal/runtime"
)

func main() {
	// If we were re-exec'd as the in-container init, take that path BEFORE
	// cobra ever parses argv. This is the child side of the re-exec.
	if runtime.IsInitProcess(os.Args) {
		if err := runtime.InitMain(); err != nil {
			fmt.Fprintln(os.Stderr, "init error:", err)
			os.Exit(1)
		}
		return // unreachable in practice: InitMain exec's away on success.
	}

	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
