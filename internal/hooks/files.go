package hooks

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/pin"
)

func (h Handler) words() []string {
	command := h.Command
	if h.Shell != "" {
		command = posixPaths(command)
	}
	words := pin.Words(command)
	if h.hasArgs {
		words = append(words, h.Command)
	}
	for _, a := range h.Args {
		words = append(append(words, a), pin.Words(a)...)
	}
	slices.Sort(words)
	return slices.Compact(words)
}

var psVar = lazyregexp.New(`(?i)\$(?:env:(\w+)|\{env:(\w+)\})`)

// posixPaths writes the paths of a PowerShell command as pin reads them:
// $env:NAME\file is ${NAME}/file.
func posixPaths(command string) string {
	command = strings.ReplaceAll(strings.ReplaceAll(command, "`", ""), `\`, "/")
	return psVar.ReplaceAllStringFunc(command, func(v string) string {
		name := strings.ToUpper(strings.Trim(v[len("$"):], "{}")[len("env:"):])
		if name == "USERPROFILE" {
			name = "HOME"
		}
		return "${" + name + "}"
	})
}

// pin hashes every regular file the handler's words name, by word.
func (h Handler) pin(p pin.Places) (map[string]string, error) {
	out := map[string]string{}
	for _, w := range h.words() {
		path := p.File(w)
		if path == "" {
			continue
		}
		sum, err := pin.HashFile(path)
		if err != nil {
			return nil, errs.Errorf("hash %s: %w", w, err)
		}
		out[w] = sum
	}
	return out, nil
}

// openEnded are the words of a user's own hook that name whatever the open
// project has there, which no approval can pin.
func (h Handler) openEnded() []string {
	var out []string
	for _, w := range h.words() {
		rel := strings.HasPrefix(w, "./") || strings.HasPrefix(w, "../")
		for _, v := range append([]string{"$PWD", "${PWD}"}, pin.ProjectVars...) {
			rel = rel || strings.HasPrefix(w, v+"/")
		}
		if rel {
			out = append(out, w)
		}
	}
	return out
}
