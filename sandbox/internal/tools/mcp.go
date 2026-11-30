package tools

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/hejw/likedocker/sandbox/internal/wire"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type execArgs struct {
	Args    []string `json:"args" jsonschema:"Executable followed by its arguments, run in the task workspace"`
	Timeout int      `json:"timeout_seconds,omitempty" jsonschema:"Wall time limit in seconds (default 120, maximum 600)"`
}
type readArgs struct {
	Path string `json:"path" jsonschema:"File relative to the task workspace"`
}
type writeArgs struct {
	Path string `json:"path"`
	Text string `json:"text"`
}
type fileResult struct {
	Text string `json:"text"`
}
type workspaceArgs struct {
	Revision string   `json:"revision,omitempty" jsonschema:"Published revision observed in a conflict response"`
	Resolve  []string `json:"resolve,omitempty" jsonschema:"Conflicting paths explicitly resolved against that revision"`
}

func Server(call wire.Handler, projectEnabled bool) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "likedocker-sandbox", Version: "1.0.0"}, nil)
	execTool := &mcp.Tool{
		Name:        "exec",
		Description: "Run an executable in the isolated task workspace. Use .venv/bin/python for the task's Python environment or bash -c for shell syntax.",
	}
	mcp.AddTool(s, execTool, func(ctx context.Context, _ *mcp.CallToolRequest, a execArgs) (*mcp.CallToolResult, wire.Result, error) {
		r, err := call(ctx, wire.Request{Op: "exec", Args: a.Args, Timeout: a.Timeout})
		return nil, r, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "read_file", Description: "Read a UTF-8 text file in this task's workspace."}, func(ctx context.Context, _ *mcp.CallToolRequest, a readArgs) (*mcp.CallToolResult, fileResult, error) {
		r, err := call(ctx, wire.Request{Op: "read", Path: a.Path})
		if err == nil && !utf8.Valid(r.Data) {
			err = errors.New("file is not UTF-8; use operator get for binary data")
		}
		return nil, fileResult{string(r.Data)}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "write_file", Description: "Write a UTF-8 text file in this task's workspace."}, func(ctx context.Context, _ *mcp.CallToolRequest, a writeArgs) (*mcp.CallToolResult, any, error) {
		_, err := call(ctx, wire.Request{Op: "write", Path: a.Path, Data: []byte(a.Text)})
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "written"}}}, nil, nil
	})
	if projectEnabled {
		for op, desc := range map[string]string{
			wire.ProjectSave: "Publish this session's project files as one revision. For explicit conflict resolution, save chooses the local paths.",
			wire.ProjectSync: "Fetch the latest project revision and preserve local edits. For explicit conflict resolution, sync chooses the published paths.",
		} {
			mcp.AddTool(s, &mcp.Tool{Name: op, Description: desc}, func(ctx context.Context, _ *mcp.CallToolRequest, a workspaceArgs) (*mcp.CallToolResult, *wire.WorkspaceResult, error) {
				r, err := call(ctx, wire.Request{Op: op, Revision: a.Revision, Resolve: a.Resolve})
				if err != nil {
					return nil, nil, err
				}
				if r.Workspace == nil {
					return nil, nil, errors.New("missing workspace result")
				}
				return &mcp.CallToolResult{IsError: r.Workspace.Rejected()}, r.Workspace, nil
			})
		}
	}
	return s
}
