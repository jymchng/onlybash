//go:build !windows

package tui

import (
	"os"
	"path/filepath"
	"testing"
)

// Card #515: defaultShell. Each of the two stands in for the other.
func TestDefaultShell(t *testing.T) {
	dir := t.TempDir()
	put := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+name+" \"$@\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	t.Setenv("PATH", dir)
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("ONLYBASH_SHELL", "")
	is := func(want, path string) {
		t.Helper()
		if got := userShell(want); got != path {
			t.Errorf("%q: %s, not %s", want, got, path)
		}
	}
	is("bash", "/bin/sh") // neither
	bash := put("bash")
	is("powershell", bash)
	is("bash", bash)
	is("", "/bin/zsh")
	pwsh := put("pwsh")
	is("powershell", pwsh)
	is("bash", bash)
	if err := os.Remove(bash); err != nil {
		t.Fatal(err)
	}
	is("bash", pwsh)
	is("", "/bin/zsh")
	if got := (&liveShell{sh: pwsh, command: "Get-Date", dir: dir, stopping: t.Context()}).run().(shellDoneMsg); got.err != nil || got.exitCode != 0 {
		t.Errorf("%+v", got)
	}
}

func TestThoughts(t *testing.T) {
	block := func(s string) any { return map[string]any{"type": "thinking", "thinking": s} }
	for want, r := range map[string]any{
		"":       nil,
		"a":      map[string]any{"text": " a "},
		"b":      map[string]any{"summary": "b"},
		"c\n\nd": map[string]any{"native": []any{block("c"), block(""), map[string]any{"type": "text", "text": "x"}, block("d\n")}},
	} {
		if got := thoughts(r); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}
