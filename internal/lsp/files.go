package lsp

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxFiles bounds the walk that finds what changed on the disk.
const maxFiles = 20000

// files is what the server was told about the files on the disk.
type files struct {
	mu   sync.Mutex
	open map[string]openFile
	seen map[string]stamp // nil before the first walk, or when there are too many
	off  bool
}

type openFile struct {
	text    string
	version int
}

type stamp struct {
	size int64
	at   time.Time
}

// projectFiles are read by servers whatever their language's extensions are.
var projectFiles = []string{"go.mod", "go.sum", "go.work", "package.json", "tsconfig.json", "jsconfig.json", "Cargo.toml", "pyproject.toml", "compile_commands.json"}

// sync tells the server about the files that changed since the last lookup:
// the agent works with bash, so nobody else does.
func (c *conn) sync() {
	c.files.mu.Lock()
	defer c.files.mu.Unlock()
	for path, f := range c.files.open {
		data, err := os.ReadFile(path)
		if err != nil {
			delete(c.files.open, path)
			_ = c.notify("textDocument/didClose", map[string]any{"textDocument": document(path)})
		} else if text := string(data); text != f.text {
			f.text = text
			f.version++
			c.files.open[path] = f
			_ = c.notify("textDocument/didChange", map[string]any{
				"textDocument": map[string]any{"uri": toURI(path), "version": f.version}, "contentChanges": []any{map[string]any{"text": text}},
			})
		}
	}
	if c.files.off {
		return
	}
	now := scan(c.root, func(name string) bool { return c.srv.language(name) != "" || slices.Contains(projectFiles, name) })
	if now == nil {
		c.files.off = true
		return
	}
	const created, changed, deleted = 1, 2, 3
	var events []any
	event := func(path string, kind int) {
		events = append(events, map[string]any{"uri": toURI(path), "type": kind})
	}
	if c.files.seen != nil {
		for path, s := range now {
			if old, ok := c.files.seen[path]; !ok {
				event(path, created)
			} else if old != s {
				event(path, changed)
			}
		}
		for path := range c.files.seen {
			if _, ok := now[path]; !ok {
				event(path, deleted)
			}
		}
	}
	c.files.seen = now
	if len(events) > 0 {
		_ = c.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": events})
	}
}

// scan finds the files below root whose name is wanted; nil when there are
// too many to look at.
func scan(root string, wanted func(name string) bool) map[string]stamp {
	now, count := map[string]stamp{}, 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a folder that cannot be read
		}
		if count++; count > maxFiles {
			return fs.ErrInvalid
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if wanted(name) {
			if st, err := d.Info(); err == nil {
				now[path] = stamp{st.Size(), st.ModTime()}
			}
		}
		return nil
	})
	if err != nil {
		return nil
	}
	return now
}

// show opens the file in the server, which answers only about open ones.
func (c *conn) show(path, text string) error {
	c.files.mu.Lock()
	defer c.files.mu.Unlock()
	if _, ok := c.files.open[path]; ok {
		return nil
	}
	c.files.open[path] = openFile{text, 1}
	return c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": toURI(path), "languageId": c.srv.language(path), "version": 1, "text": text,
	}})
}

func document(path string) map[string]any { return map[string]any{"uri": toURI(path)} }

func toURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") { // C:/…
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// fromURI is the path of a file, or the address as it is.
func fromURI(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	return filepath.FromSlash(path)
}
