//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hejw/likedocker/sandbox/internal/cluster"
)

func clusterConfig(role string, args []string, config any) error {
	fs := flag.NewFlagSet(role, flag.ContinueOnError)
	path := fs.String("config", "", "cluster service JSON configuration file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: likedocker-sandbox %s --config FILE", role)
	}
	return cluster.ReadConfig(*path, config)
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "server":
		var cfg cluster.ServerConfig
		if err := clusterConfig("server", args[1:], &cfg); err != nil {
			return err
		}
		return cluster.RunServer(ctx, cfg)
	case "help", "--help", "-h":
		fmt.Println(usage)
		fmt.Println("likedocker-sandbox server --config FILE")
		return nil
	}
	return runBackend(ctx, args)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) || (ctx.Err() != nil && errors.Is(err, context.Canceled)) {
			return
		}
		var status exitStatus
		if errors.As(err, &status) {
			os.Exit(int(status))
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
