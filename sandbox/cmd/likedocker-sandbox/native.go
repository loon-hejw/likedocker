//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/sandbox/internal/native"
	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

const projectFlags = "[--workspace ID [--tenant TENANT --owner USER]]"
const projectCommands = "workspace save|sync ID [--revision REV --resolve PATH ...]"
const nativeCommands = "create [--storage PROFILE] [--network none|public] " + projectFlags + " | list | start [--storage PROFILE] " + projectFlags + " ID | stop|sync|rm|mcp ID | exec ID -- COMMAND [ARG...] | put ID LOCAL WORKSPACE_PATH | get ID WORKSPACE_PATH LOCAL | " + projectCommands + " | doctor"

func runNative(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(nativeCommands)
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Println(nativeCommands)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	m, err := native.Open(filepath.Dir(exe))
	if err != nil {
		return err
	}
	switch args[0] {
	case "doctor", "list":
		if len(args) != 1 {
			return errors.New(nativeCommands)
		}
		if args[0] == "doctor" {
			return m.Doctor(ctx)
		}
		list, err := m.List()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(list)
	case "create":
		flags := flag.NewFlagSet("create", flag.ContinueOnError)
		var binding project.Ref
		binding.Flags(flags)
		storage := flags.String("storage", "local", "workspace storage profile")
		network := flags.String("network", "none", "none or public HTTP(S) proxy")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(nativeCommands)
		}
		ref, err := binding.Bind(os.Getuid())
		if err != nil {
			return err
		}
		id, err := m.CreateProject(ctx, *storage, *network, ref)
		if err == nil {
			fmt.Println(id)
		}
		return err
	case "start":
		flags := flag.NewFlagSet("start", flag.ContinueOnError)
		var binding project.Ref
		binding.Flags(flags)
		storage := flags.String("storage", "", "restore a missing task from this storage profile")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New(nativeCommands)
		}
		ref, err := binding.Bind(os.Getuid())
		if err != nil {
			return err
		}
		return m.StartProject(ctx, flags.Arg(0), *storage, ref)
	case "stop", "sync", "rm":
		if len(args) != 2 {
			return errors.New(nativeCommands)
		}
		return m.Lifecycle(ctx, args[0], args[1], "")
	case "workspace":
		return workspaceCLI(ctx, args, func(id string) wire.Handler {
			return func(ctx context.Context, r wire.Request) (wire.Result, error) { return m.Call(ctx, id, r) }
		})
	case "exec", "mcp", "get", "put":
		if len(args) < 2 || !wire.ValidID(args[1]) {
			return errors.New("valid task ID required")
		}
		enabled := false
		if args[0] == "mcp" && len(args) == 2 {
			t, err := m.Running(args[1])
			if err != nil {
				return err
			}
			enabled = t.Project != nil
		}
		return taskTools(ctx, args, func(ctx context.Context, r wire.Request) (wire.Result, error) { return m.Call(ctx, args[1], r) }, enabled)
	}
	return errors.New(nativeCommands)
}
