package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	settle     = 400 * time.Millisecond // a server may speak twice about a file
	maxChanged = 20                     // files of one command; a checkout changes more
	perFile    = 10
	perCheck   = 30
)

type diagnostic struct {
	Range    span   `json:"range"`
	Severity int    `json:"severity"` // 1 error, 2 warning, then hints
	Message  string `json:"message"`
	Source   string `json:"source"`
}

// published is what a server said last about a file, and how often it spoke.
type published struct {
	list  []diagnostic
	times int
}

// fileKey names a file however the server spells its address.
func fileKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func (c *conn) publish(params json.RawMessage) {
	var p struct {
		URI  string       `json:"uri"`
		List []diagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	key := fileKey(fromURI(p.URI))
	c.mu.Lock()
	c.found[key] = published{p.List, c.found[key].times + 1}
	c.mu.Unlock()
}

func (c *conn) said(path string) published {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.found[fileKey(path)]
}

// Watch finds the files that commands changed, and what the servers find
// wrong in them. Its fields are set before the first use.
type Watch struct {
	Manager *Manager
	Servers []*Server
	Root    string
	Hidden  func(path string) bool
	Limit   time.Duration // how long Check may wait for the servers

	mu   sync.Mutex
	seen map[string]stamp
	late []string                   // changed, and no server has answered yet
	told map[string]map[string]bool // by file, what is known to be wrong there
}

// Report is what is newly wrong.
type Report struct {
	Text          string
	Issues, Files int
}

func (w *Watch) scan() map[string]stamp {
	return scan(w.Root, func(name string) bool {
		s := For(w.Servers, name)
		return s != nil && !s.NoDiagnostics
	})
}

// Begin notes how the files are before the first command.
func (w *Watch) Begin() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen == nil {
		w.seen = w.scan()
	}
}

// Check looks at the files that changed since the last one. A server that
// needs longer is asked again the next time.
func (w *Watch) Check(ctx context.Context) (r Report) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.scan()
	if w.seen == nil || now == nil {
		w.seen = now
		return r
	}
	changed := w.late
	for path, s := range now {
		if w.seen[path] != s && !slices.Contains(changed, path) && (w.Hidden == nil || !w.Hidden(path)) {
			changed = append(changed, path)
		}
	}
	w.seen, w.late = now, nil
	if len(changed) == 0 || len(changed) > maxChanged {
		return r
	}
	slices.Sort(changed)
	ctx, cancel := context.WithTimeout(ctx, w.Limit)
	defer cancel()
	var out strings.Builder
	for _, srv := range w.Servers {
		var mine []string
		for _, path := range changed {
			if _, there := now[path]; there && For(w.Servers, path) == srv {
				mine = append(mine, path)
			}
		}
		if len(mine) == 0 {
			continue
		}
		c, answered := w.ask(ctx, srv, mine)
		for _, path := range mine {
			if !answered[path] {
				if c != nil {
					w.late = append(w.late, path)
				}
				continue
			}
			w.report(&r, &out, srv, path, c.said(path).list)
		}
	}
	if more := r.Issues - perCheck; more > 0 {
		fmt.Fprintf(&out, "… and %d more\n", more)
	}
	r.Text = strings.TrimSpace(out.String())
	return r
}

// ask shows the files to the server and waits for what it says about them.
// The conn is nil when there is no server to wait for.
func (w *Watch) ask(ctx context.Context, srv *Server, paths []string) (*conn, map[string]bool) {
	c, err := w.Manager.connect(srv, w.Root)
	if err != nil {
		return nil, nil // the lsp tool says why
	}
	select {
	case <-c.ready:
	case <-c.done:
		return nil, nil
	case <-ctx.Done():
		return c, nil
	}
	before, answered := map[string]int{}, map[string]bool{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text, said := string(data), c.said(path)
		c.files.mu.Lock()
		same := c.files.open[path].text == text && said.times > 0
		c.files.mu.Unlock()
		if same {
			answered[path] = true // a lookup has shown it already
			continue
		}
		before[path] = said.times
	}
	c.sync()
	for path := range before {
		data, _ := os.ReadFile(path)
		if c.show(path, string(data)) != nil {
			return c, answered
		}
		_ = c.notify("textDocument/didSave", map[string]any{"textDocument": document(path)})
	}
	last, since := -1, time.Now()
	for {
		waiting, times := false, 0
		for path, n := range before {
			said := c.said(path).times
			answered[path] = said > n
			waiting, times = waiting || !answered[path], times+said
		}
		if times != last {
			last, since = times, time.Now()
		}
		if !waiting && time.Since(since) >= settle {
			return c, answered
		}
		select {
		case <-time.After(30 * time.Millisecond):
		case <-c.done:
			return nil, nil
		case <-ctx.Done():
			return c, answered
		}
	}
}

// report adds what was not wrong in the file before, errors first.
func (w *Watch) report(r *Report, out *strings.Builder, srv *Server, path string, list []diagnostic) {
	list = slices.DeleteFunc(slices.Clone(list), func(d diagnostic) bool { return d.Severity > 2 })
	slices.SortStableFunc(list, func(a, b diagnostic) int { return cmp.Compare(a.Severity, b.Severity) })
	name := path
	if rel, err := filepath.Rel(w.Root, path); err == nil {
		name = rel
	}
	known, fresh := map[string]bool{}, 0
	for _, d := range list {
		message := srv.Hide(short(strings.ReplaceAll(d.Message, "\n", " ")))
		known[message] = true
		if w.told[path][message] {
			continue
		}
		fresh++
		if r.Issues++; r.Issues > perCheck || fresh > perFile {
			continue
		}
		kind := "error"
		if d.Severity == 2 {
			kind = "warning"
		}
		fmt.Fprintf(out, "%s:%d: %s: %s\n", name, d.Range.Start.Line+1, kind, message)
	}
	if w.told == nil {
		w.told = map[string]map[string]bool{}
	}
	w.told[path] = known
	if fresh > 0 {
		r.Files++
	}
	if fresh > perFile && r.Issues <= perCheck {
		fmt.Fprintf(out, "%s: … and %d more\n", name, fresh-perFile)
	}
}
