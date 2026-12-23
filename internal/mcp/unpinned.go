package mcp

import (
	"path"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// exactVersion is a full version or a commit: what cannot change later.
var exactVersion = lazyregexp.New(`^v?\d+(\.\d+)+([-+.]?[0-9A-Za-z][0-9A-Za-z.+-]*)?$|^[0-9a-f]{40}$`)

// runners are the commands that download a package and run it, by the words
// after the program's name. Each lists the options that name a package and
// the other options that take a value.
var runners = []struct {
	words        []string
	from, values []string
}{
	{[]string{"npx"}, []string{"-p", "--package"}, []string{"-c", "--call", "-w", "--workspace", "--registry", "--cache"}},
	{[]string{"npm", "exec"}, []string{"-p", "--package"}, []string{"-c", "--call", "-w", "--workspace", "--registry", "--cache"}},
	{[]string{"bunx"}, []string{"-p", "--package"}, nil},
	{[]string{"bun", "x"}, []string{"-p", "--package"}, nil},
	{[]string{"pnpx"}, []string{"--package"}, nil},
	{[]string{"pnpm", "dlx"}, []string{"--package"}, nil},
	{[]string{"yarn", "dlx"}, []string{"-p", "--package"}, nil},
	{[]string{"uvx"}, []string{"--from", "--with"}, []string{"-p", "--python", "--index", "--default-index", "-i", "--index-url", "--extra-index-url", "--directory", "--project", "--env-file"}},
	{[]string{"uv", "tool", "run"}, []string{"--from", "--with"}, []string{"-p", "--python", "--index", "--default-index", "-i", "--index-url", "--extra-index-url", "--directory", "--project", "--env-file"}},
	{[]string{"pipx", "run"}, []string{"--spec"}, []string{"--python", "--index-url", "-i", "--pip-args"}},
}

// Unpinned names the packages the server downloads without an exact version
// (npx, uvx and the like): an approval covers the command, not what such a
// package holds next month. Only plain command lines are understood.
func (c ServerConfig) Unpinned() []string {
	line := append([]string{c.Command}, c.Args...)
	if program(line[0]) == "cmd" && len(line) > 2 && strings.EqualFold(line[1], "/c") {
		line = line[2:] // how npx is started on Windows
	}
	line[0] = program(line[0])
	for _, r := range runners {
		if len(line) > len(r.words) && slices.Equal(line[:len(r.words)], r.words) {
			return unpinned(line[len(r.words):], r.from, r.values)
		}
	}
	return nil
}

// UnpinnedNote says what an approval leaves open, or "".
func UnpinnedNote(packages []string) string {
	if len(packages) == 0 {
		return ""
	}
	return "no exact version for " + strings.Join(packages, ", ") + ": what is downloaded can change after you approve it"
}

func program(command string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(command, `\`, "/")))
	return strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".cmd")
}

func unpinned(args, from, values []string) []string {
	var out []string
	check := func(pkg string) {
		if pkg != "" && !pinned(pkg) && !slices.Contains(out, pkg) {
			out = append(out, pkg)
		}
	}
	named := false // the package comes from an option, so the word is its program
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			continue
		}
		if !strings.HasPrefix(a, "-") {
			if !named {
				check(a)
			}
			break
		}
		flag, value, joined := strings.Cut(a, "=")
		isFrom := slices.Contains(from, flag)
		if !joined && (isFrom || slices.Contains(values, flag)) && i+1 < len(args) {
			i++
			value = args[i]
		}
		if isFrom {
			named = named || flag != "--with"
			check(value)
		}
	}
	return out
}

func pinned(pkg string) bool {
	if strings.HasPrefix(pkg, ".") || strings.HasPrefix(pkg, "/") || strings.HasPrefix(pkg, "file:") {
		return true // a local folder, not a download
	}
	if _, v, ok := strings.Cut(pkg, "=="); ok {
		return exactVersion.MatchString(v)
	}
	i := strings.LastIndexAny(pkg, "@#")
	return i > 0 && exactVersion.MatchString(pkg[i+1:])
}
