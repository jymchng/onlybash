package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionExport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sessions":
			_, _ = io.WriteString(w, `{"sessions":[{"session_id":"ses_1","title":"my talk"},{"session_id":"ses_2","title":"quiet"}]}`)
		case "/v1/agents":
			_, _ = io.WriteString(w, `{"agents":[]}`)
		case "/v1/sessions/ses_1/transcript":
			_, _ = io.WriteString(w, `{"entries":[{"role":"user","content":"hi"},{"role":"tool","name":"x","content":"`+strings.Repeat("w ", 4000)+`"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"transcript"}}`)
		}
	}))
	defer srv.Close()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := t.TempDir()
	file, dashed := filepath.Join(dir, "a.md"), filepath.Join(dir, "-b")
	for _, c := range []struct {
		args     []string
		code     int
		out, err string
	}{
		{[]string{"my talk"}, exitOK, "❯ hi", ""},
		{[]string{"ses_1", "-", "--all"}, exitOK, "❯ hi", ""},
		{[]string{"ses_1", file}, exitOK, "Conversation exported to " + file, ""},
		{[]string{"ses_1", file}, exitError, "", "already there and was not changed; --force replaces it"},
		{[]string{"ses_1", file, "--force", "--all", "--json"}, exitOK, `"bytes": 8`, ""},
		{[]string{"--", "ses_1", dashed}, exitOK, "exported", ""},
		{[]string{"quiet"}, exitError, "", "this conversation is empty"},
		{[]string{"quiet", filepath.Join(dir, "none.txt")}, exitError, "", "this conversation is empty"},
		{[]string{"ses_1", filepath.Join(dir, "no", "x")}, exitError, "", "there is no folder"},
		{[]string{"nobody"}, exitError, "", "no session matching"},
		{nil, exitUsage, "", "expected a session id or name"},
		{[]string{"a", "b", "c"}, exitUsage, "", "expected a session id or name"},
	} {
		code, out, errOut := run(append([]string{"session", "export", "--server", srv.URL}, c.args...)...)
		if code != c.code || !strings.Contains(out, c.out) || !strings.Contains(errOut, c.err) {
			t.Errorf("%q: %d %.200q %q", c.args, code, out, errOut)
		}
		if len(c.args) > 0 && strings.Contains(out, "more; export with --all") != (c.args[0] == "my talk") {
			t.Errorf("%q: cut wrongly", c.args)
		}
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "## User\n\nhi") || len(b) < 8000 {
		t.Errorf("file %.100q", b)
	}
	if l, _ := os.ReadDir(dir); len(l) != 2 {
		t.Errorf("files: %v", l)
	}
}
