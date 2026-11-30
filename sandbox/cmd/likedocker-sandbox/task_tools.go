//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/hejw/likedocker/sandbox/internal/tools"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("task exited with status %d", s) }

func workspaceCLI(ctx context.Context, args []string, handler func(string) wire.Handler) error {
	if len(args) < 3 || !wire.ValidID(args[2]) {
		return errors.New(projectCommands)
	}
	req := wire.Request{}
	switch args[1] {
	case "save":
		req.Op = wire.ProjectSave
	case "sync":
		req.Op = wire.ProjectSync
	default:
		return errors.New(projectCommands)
	}
	flags := flag.NewFlagSet("workspace "+args[1], flag.ContinueOnError)
	flags.StringVar(&req.Revision, "revision", "", "observed conflict revision")
	flags.Func("resolve", "resolve this path using the draft (save) or published version (sync)", func(s string) error { req.Resolve = append(req.Resolve, s); return nil })
	if err := flags.Parse(args[3:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(projectCommands)
	}
	if err := req.ValidateTool(); err != nil {
		return err
	}
	r, err := handler(args[2])(ctx, req)
	if err != nil {
		return err
	}
	if r.Workspace == nil {
		return errors.New("missing workspace response")
	}
	if err = json.NewEncoder(os.Stdout).Encode(r.Workspace); err != nil {
		return err
	}
	if r.Workspace.Rejected() {
		return exitStatus(2)
	}
	return nil
}

func taskTools(ctx context.Context, args []string, call wire.Handler, projectEnabled bool) error {
	switch args[0] {
	case "exec":
		if len(args) < 3 {
			return errors.New(usage)
		}
		argv := args[2:]
		if argv[0] == "--" {
			argv = argv[1:]
		}
		req := wire.Request{Op: "exec", Args: argv}
		if err := req.ValidateTool(); err != nil {
			return err
		}
		result, err := call(ctx, req)
		if err != nil {
			return err
		}
		if _, err = fmt.Fprint(os.Stdout, result.Stdout); err != nil {
			return err
		}
		if _, err = fmt.Fprint(os.Stderr, result.Stderr); err != nil {
			return err
		}
		if result.Truncated {
			fmt.Fprintln(os.Stderr, "sandbox output truncated")
		}
		if result.TimedOut {
			return exitStatus(124)
		}
		if result.ExitCode != 0 {
			return exitStatus(result.ExitCode)
		}
		return nil
	case "mcp":
		if len(args) != 2 {
			return errors.New(usage)
		}
		return tools.Server(call, projectEnabled).Run(ctx, tools.StdioTransport(os.Stdin, os.Stdout))
	case "put":
		if len(args) != 4 {
			return errors.New(usage)
		}
		f, e := os.Open(args[2])
		if e != nil {
			return e
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return errors.New("expected a regular input file")
		}
		data, e := wire.ReadLimited(f, wire.MaxFile)
		if e != nil {
			return e
		}
		_, e = call(ctx, wire.Request{Op: "write", Path: args[3], Data: data})
		return e
	case "get":
		if len(args) != 4 {
			return errors.New(usage)
		}
		r, e := call(ctx, wire.Request{Op: "read", Path: args[2]})
		if e != nil {
			return e
		}
		f, e := os.OpenFile(args[3], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(r.Data)
		if e = errors.Join(e, f.Close()); e != nil {
			return errors.Join(e, os.Remove(args[3]))
		}
		return nil
	}
	return errors.New(usage)
}
