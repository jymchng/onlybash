package hooks

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pin"
)

func (h Handler) words() []string {
	words := pin.Words(h.Command)
	if h.hasArgs {
		words = append(words, h.Command)
	}
	for _, a := range h.Args {
		words = append(append(words, a), pin.Words(a)...)
	}
	slices.Sort(words)
	return slices.Compact(words)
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
