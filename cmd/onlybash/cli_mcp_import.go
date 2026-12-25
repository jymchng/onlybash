package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/termtext"
)

const desktopFile = "claude_desktop_config.json"

// desktopSettings finds Claude Desktop's settings: on a Mac, on Windows, and
// from WSL those of Windows.
func desktopSettings(goos, home string, getenv func(string) string) (string, error) {
	switch {
	case goos == "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude", desktopFile), nil
	case goos == "windows" && getenv("APPDATA") != "":
		return filepath.Join(getenv("APPDATA"), "Claude", desktopFile), nil
	case goos == "linux" && getenv("WSL_DISTRO_NAME") != "":
		found, _ := filepath.Glob("/mnt/c/Users/*/AppData/Roaming/Claude/" + desktopFile)
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			return "", errs.Errorf("several people have Claude Desktop here; name the file of yours: %s", strings.Join(found, ", "))
		}
		return "", errs.Errorf("no settings of Claude Desktop are in /mnt/c/Users; name the file: onlybash mcp add-from-claude-desktop FILE")
	}
	return "", errs.Errorf("Claude Desktop's settings are looked for on macOS, Windows and WSL only; name the file: onlybash mcp add-from-claude-desktop FILE")
}

// mcpImport adds servers of Claude Desktop that the person chooses.
func mcpImport(wd string, args []string, in io.Reader, stdout, stderr io.Writer) int {
	f, rest, err := parseMCPFlags(args)
	if err == nil && len(rest) > 1 {
		f, args, err = f.parse(rest[1:])
		rest = append(rest[:1], args...)
	}
	if err != nil || len(rest) > 1 {
		if err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
		}
		fmt.Fprintln(stderr, "usage: onlybash mcp add-from-claude-desktop [-s local|project|user] [FILE]")
		return exitUsage
	}
	path := strings.Join(rest, "")
	if path == "" {
		home, _ := os.UserHomeDir()
		if path, err = desktopSettings(runtime.GOOS, home, os.Getenv); err != nil {
			return fail(stderr, err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fail(stderr, err)
	}
	var file struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return fail(stderr, errs.Errorf("%s: %w", path, err))
	}
	var names []string
	servers := map[string]mcp.ServerConfig{}
	for _, name := range sortedNames(file.Servers) {
		var c mcp.ServerConfig
		switch err := json.Unmarshal(file.Servers[name], &c); {
		case !mcp.ValidName(name):
			fmt.Fprintf(stderr, "%q is left out: a name has letters, digits, - and _ only. Add it with: onlybash mcp add-json NAME JSON\n", termtext.Printable(name))
		case err != nil:
			fmt.Fprintf(stderr, "%q is left out: %v\n", name, err)
		default:
			names = append(names, name)
			servers[name] = c
		}
	}
	if len(names) == 0 {
		fmt.Fprintf(stdout, "No MCP servers to add in %s\n", termtext.Printable(path))
		return exitOK
	}
	fmt.Fprintf(stdout, "MCP servers in %s:\n", termtext.Printable(path))
	for i, name := range names {
		c := servers[name].Hidden()
		what := c.URL
		if c.Transport() == mcp.TypeStdio {
			what = strings.Join(append([]string{c.Command}, c.Args...), " ")
		}
		fmt.Fprintf(stdout, "  %d  %s  %s\n", i+1, name, termtext.Printable(what))
	}
	fmt.Fprint(stdout, "Which ones? [all, none, or numbers such as 1,3] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	chosen, err := chosenNames(names, line)
	if err != nil {
		return fail(stderr, err)
	}
	if len(chosen) == 0 {
		fmt.Fprintln(stdout, "\nNothing was added.")
		return exitOK
	}
	entries, err := config.MCPEntries(wd)
	if err != nil {
		return fail(stderr, err)
	}
	code := exitOK
	for _, name := range chosen {
		as := name
		for n := 1; slices.ContainsFunc(entries, func(e mcp.Entry) bool { return e.Name == as }); n++ {
			as = name + "_" + strconv.Itoa(n)
		}
		cfg := servers[name]
		if addServer(wd, f.scope, as, &cfg, stdout, stderr) != exitOK {
			code = exitError
			continue
		}
		entries = append(entries, mcp.Entry{Name: as})
	}
	return code
}

// chosenNames reads the answer. No answer chooses nothing.
func chosenNames(names []string, answer string) ([]string, error) {
	switch answer = strings.ToLower(strings.TrimSpace(answer)); answer {
	case "", "none", "n", "no":
		return nil, nil
	case "all", "a":
		return names, nil
	}
	var out []string
	for _, w := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.Atoi(w)
		if err != nil || n < 1 || n > len(names) {
			return nil, errs.Errorf("%q is none of the numbers 1 to %d; nothing was added", w, len(names))
		}
		if !slices.Contains(out, names[n-1]) {
			out = append(out, names[n-1])
		}
	}
	return out, nil
}

func sortedNames(m map[string]json.RawMessage) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
