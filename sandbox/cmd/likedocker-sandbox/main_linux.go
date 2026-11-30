package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/hejw/likedocker/sandbox/internal/cluster"
	"github.com/hejw/likedocker/sandbox/internal/host"
	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

const usage = "likedocker-sandbox [firecracker] create --storage PROFILE [--cpus N --memory MiB --disk GiB] " + projectFlags + " | list | start|stop|rm|mcp ID | exec ID -- COMMAND [ARG...] | put ID LOCAL WORKSPACE_PATH | get ID WORKSPACE_PATH LOCAL | " + projectCommands + " | doctor\nlikedocker-sandbox native " + nativeCommands + "\nlikedocker-sandbox worker --config FILE"

func runBackend(ctx context.Context, args []string) error {
	if args[0] == "worker" {
		var cfg cluster.WorkerConfig
		if err := clusterConfig("worker", args[1:], &cfg); err != nil {
			return err
		}
		return cluster.RunWorker(ctx, cfg)
	}
	if args[0] == "native" {
		return runNative(ctx, args[1:])
	}
	if args[0] == "firecracker" {
		args = args[1:]
		if len(args) == 0 {
			return errors.New(usage)
		}
		if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
			fmt.Println(usage)
			return nil
		}
	}
	switch args[0] {
	case "workspace":
		return workspaceCLI(ctx, args, func(id string) wire.Handler { path, _ := wire.ToolsSocket(id); return wire.Local(path).Call })
	case "mcp", "put", "get", "exec":
		if len(args) < 2 {
			return errors.New(usage)
		}
		path, err := wire.ToolsSocket(args[1])
		if err != nil {
			return err
		}
		call := wire.Local(path).Call
		enabled := false
		if args[0] == "mcp" {
			info, err := call(ctx, wire.Request{Op: "project_enabled"})
			if err != nil && err.Error() != "unknown tool" {
				return err
			}
			enabled = info.Stdout == "true"
		}
		return taskTools(ctx, args, call, enabled)
	}
	if os.Geteuid() != 0 {
		return errors.New("VM administration requires root; use sudo for the management CLI")
	}
	if args[0] == "doctor" {
		return host.KVM()
	}
	if args[0] == "stop" && len(args) == 2 {
		return host.Stop(args[1])
	}
	c, e := host.LoadConfig()
	if e != nil {
		return e
	}
	switch args[0] {
	case "_supervise":
		if len(args) != 4 {
			return errors.New(usage)
		}
		uid, e := strconv.Atoi(args[3])
		if e != nil {
			return e
		}
		ready := os.NewFile(3, "ready")
		if ready == nil {
			return errors.New("missing supervisor pipe")
		}
		return c.Supervise(args[1], args[2], uid, ready)
	case "create":
		fs := flag.NewFlagSet("create", flag.ContinueOnError)
		var binding project.Ref
		binding.Flags(fs)
		p := fs.String("storage", "", "registered NFS or S3 storage profile")
		cpu := fs.Int("cpus", 2, "virtual CPUs")
		mem := fs.Int("memory", 2048, "guest RAM in MiB")
		disk := fs.Int("disk", 8, "root disk in GiB")
		if e = fs.Parse(args[1:]); e != nil {
			return e
		}
		if fs.NArg() != 0 || *p == "" {
			return errors.New(usage)
		}
		if e = host.KVM(); e != nil {
			return e
		}
		uid, e := host.OperatorUID()
		if e != nil {
			return e
		}
		ref, e := binding.Bind(uid)
		if e != nil {
			return e
		}
		t, e := c.CreateProject(*p, *cpu, *mem, *disk, ref)
		if e != nil {
			return e
		}
		if e = c.Start(t.ID); e != nil {
			return fmt.Errorf("task %s created, startup failed: %w", t.ID, e)
		}
		fmt.Println(t.ID)
		return nil
	case "start", "rm":
		if len(args) != 2 {
			return errors.New(usage)
		}
		if args[0] == "start" {
			return c.Start(args[1])
		}
		return c.Remove(args[1])
	case "list":
		if len(args) != 1 {
			return errors.New(usage)
		}
		list, e := c.List()
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(list)
	}
	return errors.New(usage)
}
