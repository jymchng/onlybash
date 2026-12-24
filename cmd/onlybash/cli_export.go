package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/export"
)

// sessionExport implements `onlybash session export`: a stored conversation
// for a person, in a file or on stdout.
func sessionExport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session export [--all] [--force] <id|name> [file]", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	all := fs.Bool("all", false, "keep long tool inputs and results whole")
	force := fs.Bool("force", false, "replace a file that is already there")
	var words []string
	for {
		code, ok, rest := parseFlags(fs, args, stderr)
		if !ok {
			return code
		}
		if len(rest) == 0 {
			break
		}
		if args[len(args)-len(rest)-min(1, len(args)-len(rest))] == "--" {
			words = append(words, rest...)
			break
		}
		// Flags may also follow the name: go on after it.
		words, args = append(words, rest[0]), rest[1:]
	}
	if len(words) == 0 || len(words) > 2 || words[0] == "" {
		return usageError(stderr, "session export: expected a session id or name, and at most one file (quote a name with spaces)")
	}
	ctx, cancel := signalContext()
	defer cancel()
	c, ref := newAPIClient(cf), words[0]
	if pc, _, onHost, ok := remoteTarget(ctx, c, ref); ok {
		c, ref = pc, onHost
	}
	session, err := resolveAttachment(ctx, c, ref)
	if err != nil {
		return fail(stderr, err)
	}
	o := export.Options{Title: session.Title, Session: session.ID, Time: time.Now(), All: *all}
	if len(words) == 1 || words[1] == "-" {
		if err := export.Conversation(ctx, c, stdout, o); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	path, err := filepath.Abs(words[1])
	if err != nil {
		return fail(stderr, err)
	}
	o.Markdown = export.IsMarkdown(path)
	size, err := export.Save(path, *force, func(w io.Writer) error { return export.Conversation(ctx, c, w, o) })
	if errors.Is(err, export.ErrExists) {
		err = errs.Errorf("%s is already there and was not changed; --force replaces it", path)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, map[string]any{"session_id": session.ID, "path": path, "bytes": size})
		return exitOK
	}
	fmt.Fprintf(stdout, "Conversation exported to %s (%s)\n", strings.TrimSpace(path), export.Size(size))
	return exitOK
}
