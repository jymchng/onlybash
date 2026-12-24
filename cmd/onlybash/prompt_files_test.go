package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestPromptFiles(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "style.md")
	if err := os.WriteFile(file, []byte("From the file.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{{"", "text", "text"}, {file, "", "From the file.\n"}, {file, "text", "From the file.\n\ntext"}} {
		if got, err := withFile("system-prompt", c[0], c[1]); err != nil || got != c[2] {
			t.Errorf("%q: %q %v", c, got, err)
		}
	}
}

// What cannot be read or used ends the start: no server is asked.
func TestPromptOptionsThatCannotBeUsed(t *testing.T) {
	configHome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runtime/info" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"capabilities":["sessions","settings"]}`))
	}))
	defer server.Close()
	bad := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(bad, []byte(`{"a":{"description":"d"`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		want string
		args []string
	}{
		{"--system-prompt-file: open /no/such", []string{"-p", "--system-prompt-file", "/no/such"}},
		{"--append-system-prompt-file: open /no/such", []string{"-p", "--append-system-prompt-file", "/no/such"}},
		{"--agents file not found: /no/such", []string{"-p", "--agents", "/no/such"}},
		{"--agents takes a JSON object, or a file path only with --print (-p)", []string{"--bg", "--agents", bad}},
		{"invalid --agents configuration:\ninvalid JSON", []string{"-p", "--agents", bad}},
		{"invalid --agents configuration:\na: description is required\nb: tools is empty", []string{"-p", "--agents", `{"a":{},"b":{"description":"d","tools":""}}`}},
		{"--agents needs a newer OnlyBash server", []string{"-p", "--agents", `{"a":{"description":"d"}}`}},
		{"--autocompact must be auto or a number of tokens", []string{"-p", "--autocompact", "soon"}},
	} {
		code, _, errOut := run(append(append([]string{}, c.args...), "--server", server.URL, "hi")...)
		if code == exitOK || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: %d %q", c.args, code, errOut)
		}
	}
	if _, notes, err := agentsFlag(`{"a":{"description":"d","hooks":{}}}`, false); err != nil || len(notes) != 1 || notes[0] != `--agents: a: the field "hooks" has no effect here; --settings takes hooks for one conversation` {
		t.Errorf("%q %v", notes, err)
	}
}

func TestAutoCompactFlag(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]int{
		"auto": config.DefaultAutoCompactTokens, "200000": 200_000, "200k": 200_000, "200": 200_000, "1M": 1_000_000, "1000": 1_000_000, "32k": 32_000,
		"0": 0, "50": 0, "off": 0, "-5": 0, "": 0,
	} {
		s := &config.Settings{}
		err := autoCompactFlag(value, s)
		if (err != nil) != (want == 0) || s.AutoCompactTokens != want || want > 0 && !*s.AutoCompact {
			t.Errorf("%q: %d %v", value, s.AutoCompactTokens, err)
		}
		// A run reads it from its task, like --settings.
		task, err := s.TaskFlag()
		if back, perr := config.ParseTaskFlag(task, false); want > 0 && (err != nil || perr != nil || back.AutoCompactTokens != want) {
			t.Errorf("%q in the task: %s %v %v", value, task, err, perr)
		}
	}
}
