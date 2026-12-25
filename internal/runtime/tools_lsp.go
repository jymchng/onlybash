package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/lsp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pin"
)

const lspToolName = "lsp"

// Languages are the language servers of the plugins that are switched on.
type Languages struct {
	Manager *lsp.Manager
	Servers []*lsp.Server

	mu    sync.Mutex
	root  string     // where watch is for; a conversation can go into a worktree
	watch *lsp.Watch // nil in a repository that nobody trusts
}

// watchFiles notes the files before a command that may change them; nil when
// no language server looks at them afterwards.
func (cfg *Config) watchFiles(command string) *lsp.Watch {
	l := cfg.Languages
	if l == nil || len(l.Servers) == 0 || readOnlyCommand(command, cfg.Workspace) {
		return nil
	}
	root := pin.Resolved(cfg.Workspace)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.root != root {
		l.root, l.watch = root, nil
		if config.TrustedRepository(cfg.Workspace) {
			l.watch = &lsp.Watch{Manager: l.Manager, Servers: l.Servers, Root: root, Hidden: cfg.hidden, Limit: 5 * time.Second}
			l.watch.Begin()
		}
	}
	return l.watch
}

// noteDiagnostics tells the model what is newly wrong in the files that its
// command changed, and the person how much.
func noteDiagnostics(ctx context.Context, watch *lsp.Watch, r *toolResult) {
	found := watch.Check(ctx)
	if found.Text == "" || r.Data == nil {
		return
	}
	r.Data["diagnostics"] = "New errors and warnings of the language server in files that changed:\n" + found.Text
	r.found = fmt.Sprintf("Found %d new diagnostic %s in %d %s", found.Issues, pluralWord(found.Issues, "issue", "issues"), found.Files, pluralWord(found.Files, "file", "files"))
}

// hidden says that a rule keeps the agent from reading the file.
func (cfg *Config) hidden(path string) bool {
	d, _ := cfg.Rules.decide("read", path, cfg.Workspace)
	return d == ruleDeny
}

const lspDescription = `Ask the project's language server about a symbol. It knows the code, where grep knows only its text. It reads, and changes nothing.
- definition, references, implementations: where they are.
- hover: the symbol's type and documentation.
- callers, callees: the functions that call this one, and those it calls.
- symbols: what the file declares.
- workspace_symbols: names in the whole project that match symbol.
Give the line and the symbol's name on it, as grep -n prints them. Extensions with a server: `

func (e *EngineImpl) lspTool(cfg *Config, ws *Workspace) tool {
	var exts []string
	for _, s := range cfg.Languages.Servers {
		exts = append(exts, s.Extensions()...)
	}
	return tool{
		schema: model.ToolSchema{
			Name:        lspToolName,
			Description: lspDescription + strings.Join(exts, " "),
			Parameters: objectSchema(map[string]any{
				"operation": map[string]any{"type": "string", "enum": lsp.Operations},
				"path":      stringSchema("The file. For workspace_symbols any file of the language."),
				"line":      typeSchema("integer", "The line of the symbol, counting from 1. Not for symbols and workspace_symbols."),
				"symbol":    stringSchema("The symbol's name as it stands on the line. Not for symbols."),
			}, "operation", "path"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args struct {
				Operation string `json:"operation"`
				Path      string `json:"path"`
				Line      int    `json:"line"`
				Symbol    string `json:"symbol"`
			}
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			srv := lsp.For(cfg.Languages.Servers, args.Path)
			if srv == nil {
				return errorResult("no language server is installed for %q; use grep", filepath.Base(args.Path))
			}
			data, refused := e.openForRead(ctx, cfg, ws, "read", args.Path, 10<<20)
			if refused != nil {
				return *refused
			}
			// A language server builds what it reads, so the project's code
			// can run: build scripts, macros, plugins of the compiler.
			if !config.TrustedRepository(cfg.Workspace) {
				return errorResult("no language server starts here: it can run code of the project, and the person has not trusted this git repository. They can, with: %s. Use grep meanwhile", config.TrustCommand(cfg.Workspace))
			}
			path, err := resolveWorkspacePath(ws, cfg, args.Path)
			if err != nil {
				return errorResult("%v", err)
			}
			text, err := cfg.Languages.Manager.Ask(ctx, srv, lsp.Query{
				Operation: args.Operation, Root: pin.Resolved(cfg.Workspace), Path: path, Text: string(data), Line: args.Line, Symbol: args.Symbol,
				Hidden: cfg.hidden,
			})
			if err != nil {
				return errorResult("%s", srv.Hide(err.Error()))
			}
			return toolResult{Data: map[string]any{"result": srv.Hide(text)}}
		},
	}
}
