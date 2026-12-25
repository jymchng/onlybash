package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/termtext"
)

// mcpServe offers the bash tool to another MCP client over standard input and
// output, as "claude mcp serve" does its tools.
func mcpServe(wd string, in io.Reader, stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		return fail(stderr, err)
	}
	if in == io.Reader(os.Stdin) && isTerminal(os.Stdin) {
		fmt.Fprintf(stderr, "Waiting for an MCP client on standard input. Commands run in %s. ctrl+c ends it.\n", termtext.Printable(wd))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bash, end := server.BashFor(cfg, wd)
	defer end()
	schema := runtime.ServedBash()
	s := &mcp.Served{Name: "onlybash", Version: version, Tools: []mcp.Tool{{Name: schema.Name, Description: schema.Description, InputSchema: schema.Parameters}},
		Call: func(ctx context.Context, _ string, args json.RawMessage) (string, bool) { return bash(ctx, args) }}
	if err := s.Run(ctx, in, stdout); err != nil {
		return fail(stderr, err)
	}
	return exitOK
}
