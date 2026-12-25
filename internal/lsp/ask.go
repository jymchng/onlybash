package lsp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// The lookups.
const (
	Definition       = "definition"
	References       = "references"
	Hover            = "hover"
	Symbols          = "symbols"
	WorkspaceSymbols = "workspace_symbols"
	Implementations  = "implementations"
	Callers          = "callers"
	Callees          = "callees"
)

// Operations are the lookups, as a tool offers them.
var Operations = []string{Definition, References, Hover, Symbols, WorkspaceSymbols, Implementations, Callers, Callees}

const maxShown = 100 // places in one answer

// Query is one lookup.
type Query struct {
	Operation string
	Root      string // the project
	Path      string // a file, with its full path; it chooses the server
	Text      string // what is in it
	Line      int    // counted from 1
	Symbol    string // a name on that line; for WorkspaceSymbols what to search
	// Hidden says that nothing of a file may be shown.
	Hidden func(path string) bool
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type span struct {
	Start position `json:"start"`
}

type location struct {
	URI   string `json:"uri"`
	Range span   `json:"range"`
	// A LocationLink has these instead.
	TargetURI   string `json:"targetUri"`
	TargetRange span   `json:"targetSelectionRange"`
}

type symbol struct {
	Name     string   `json:"name"`
	Detail   string   `json:"detail"`
	Kind     int      `json:"kind"`
	URI      string   `json:"uri"` // of a call hierarchy's item
	Range    span     `json:"selectionRange"`
	Location location `json:"location"`
	Parent   string   `json:"containerName"`
	Children []symbol `json:"children"`
}

// Ask answers a query as text.
func (m *Manager) Ask(ctx context.Context, srv *Server, q Query) (string, error) {
	at := position{Line: q.Line - 1}
	needsPlace := q.Operation != Symbols && q.Operation != WorkspaceSymbols
	if needsPlace {
		var err error
		if at.Character, err = column(q.Text, q.Line, q.Symbol); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(srv.RequestTimeout, requestTimeout))
	defer cancel()
	c, err := m.open(ctx, srv, q.Root, q.Path, q.Text)
	if err != nil {
		return "", err
	}
	settled := c.settled(ctx)
	a := &answer{q: q, files: map[string][]string{}}
	params := map[string]any{"textDocument": document(q.Path)}
	if needsPlace {
		params["position"] = at
	}
	var raw json.RawMessage
	switch q.Operation {
	case Definition, Implementations, References:
		method := "textDocument/definition"
		switch q.Operation {
		case Implementations:
			method = "textDocument/implementation"
		case References:
			method = "textDocument/references"
			params["context"] = map[string]any{"includeDeclaration": true}
		}
		if err := c.ask(ctx, method, params, &raw); err != nil {
			return "", err
		}
		if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '{' {
			raw = bytes.Join([][]byte{{'['}, raw, {']'}}, nil)
		}
		var places []location
		if err := unmarshal(raw, &places); err != nil {
			return "", err
		}
		for _, l := range places {
			if l.TargetURI != "" {
				l.URI, l.Range = l.TargetURI, l.TargetRange
			}
			a.place(l.URI, l.Range.Start, "")
		}
	case Hover:
		var h struct {
			Contents json.RawMessage `json:"contents"`
		}
		if err := c.ask(ctx, "textDocument/hover", params, &h); err != nil {
			return "", err
		}
		a.out.WriteString(strings.TrimSpace(marked(h.Contents)))
	case Symbols:
		var list []symbol
		if err := c.ask(ctx, "textDocument/documentSymbol", params, &list); err != nil {
			return "", err
		}
		a.outline(list, "")
	case WorkspaceSymbols:
		var list []symbol
		if err := c.ask(ctx, "workspace/symbol", map[string]any{"query": q.Symbol}, &list); err != nil {
			return "", err
		}
		for _, s := range list {
			name := s.title()
			if s.Parent != "" {
				name += " in " + s.Parent
			}
			a.place(s.Location.URI, s.Location.Range.Start, name)
		}
	case Callers, Callees:
		var items []json.RawMessage
		if err := c.ask(ctx, "textDocument/prepareCallHierarchy", params, &items); err != nil {
			return "", err
		}
		method := "callHierarchy/incomingCalls"
		if q.Operation == Callees {
			method = "callHierarchy/outgoingCalls"
		}
		for _, item := range items {
			var list []struct {
				From, To *symbol
			}
			if err := c.ask(ctx, method, map[string]any{"item": item}, &list); err != nil {
				return "", err
			}
			for _, l := range list {
				if s := cmp.Or(l.From, l.To); s != nil {
					a.place(s.URI, s.Range.Start, s.title())
				}
			}
		}
	default:
		return "", errs.Errorf("operation %q is not known: %s", q.Operation, strings.Join(Operations, ", "))
	}
	return a.text(settled && !c.working()), nil
}

// ask repeats a request that the server drops because its view of the files
// changed meanwhile, as it does while it reads the project.
func (c *conn) ask(ctx context.Context, method string, params, result any) error {
	for try := 1; ; try++ {
		err := c.call(ctx, method, params, result)
		var e *rpcError
		if try == 6 || !errors.As(err, &e) || e.Code != -32801 && e.Code != -32802 {
			return err
		}
		select {
		case <-time.After(time.Duration(try) * 200 * time.Millisecond):
		case <-ctx.Done():
			return err
		}
	}
}

func unmarshal(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// column finds a name in a line, counted as the protocol counts: from 0, in
// UTF-16 units. The name stands by itself where it can.
func column(text string, line int, name string) (int, error) {
	lines := strings.Split(text, "\n")
	if line < 1 || line > len(lines) {
		return 0, errs.Errorf("line %d: the file has %d lines", line, len(lines))
	}
	if name == "" {
		return 0, errors.New("symbol is required: a name on that line")
	}
	l, first := lines[line-1], -1
	word := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(l[from:], name)
		if i < 0 {
			break
		}
		i += from
		if first < 0 {
			first = i
		}
		before, _ := utf8.DecodeLastRuneInString(l[:i])
		after, _ := utf8.DecodeRuneInString(l[i+len(name):])
		if !word(before) && !word(after) {
			first = i
			break
		}
		from = i + len(name)
	}
	if first < 0 {
		return 0, errs.Errorf("line %d does not have %q: %s", line, name, short(l))
	}
	return len(utf16.Encode([]rune(l[:first]))), nil
}

func short(line string) string {
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return line
}

type answer struct {
	q      Query
	out    calls.Builder
	files  map[string][]string // the lines of those that were read
	shown  int
	more   int
	hidden int
}

// place adds a line: where it is, and what it is or what the file has there.
func (a *answer) place(uri string, at position, what string) {
	path := fromURI(uri)
	if a.q.Hidden != nil && a.q.Hidden(path) {
		a.hidden++
		return
	}
	if a.shown++; a.shown > maxShown {
		a.more++
		return
	}
	if what == "" {
		lines, ok := a.files[path]
		if !ok {
			if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() && st.Size() < 10<<20 {
				data, _ := os.ReadFile(path)
				lines = strings.Split(string(data), "\n")
			}
			a.files[path] = lines
		}
		if at.Line >= 0 && at.Line < len(lines) {
			what = short(lines[at.Line])
		}
	}
	if rel, err := filepath.Rel(a.q.Root, path); err == nil && filepath.IsLocal(rel) {
		path = rel
	}
	fmt.Fprintf(&a.out, "%s:%d: %s\n", path, at.Line+1, what)
}

func (a *answer) outline(list []symbol, indent string) {
	for _, s := range list {
		at := s.Range.Start
		if s.Location.URI != "" { // the old form, without children
			at = s.Location.Range.Start
		}
		if a.shown++; a.shown > 5*maxShown {
			a.more++
		} else {
			fmt.Fprintf(&a.out, "%d: %s%s\n", at.Line+1, indent, s.title())
		}
		a.outline(s.Children, indent+"  ")
	}
}

func (a *answer) text(settled bool) string {
	if a.more > 0 {
		fmt.Fprintf(&a.out, "… and %d more\n", a.more)
	}
	if a.hidden > 0 {
		fmt.Fprintf(&a.out, "%d in files that a permission rule keeps from you\n", a.hidden)
	}
	s := strings.TrimRight(a.out.String(), "\n")
	if s == "" {
		s = "Nothing found."
	}
	if !settled && a.q.Operation != Hover && a.q.Operation != Symbols {
		s += "\nThe language server is still reading the project, so this may be incomplete: ask again, or use grep."
	}
	return s
}

// kinds are the protocol's SymbolKind, from 1.
var kinds = strings.Fields("file module namespace package class method property field constructor enum interface function variable constant string number boolean array object key null member struct event operator type")

func (s *symbol) title() string {
	out := s.Name
	if s.Kind > 0 && s.Kind <= len(kinds) {
		out = kinds[s.Kind-1] + " " + out
	}
	if s.Detail != "" {
		out += " " + short(strings.ReplaceAll(s.Detail, "\n", " "))
	}
	return out
}

// marked reads the forms that a hover's text can have.
func marked(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var parts []string
		for _, r := range list {
			parts = append(parts, marked(r))
		}
		return strings.Join(parts, "\n\n")
	}
	var one struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(raw, &one)
	var lines []string
	for _, l := range strings.Split(one.Value, "\n") {
		if !strings.HasPrefix(l, "```") { // some servers send Markdown whatever they are asked
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}
