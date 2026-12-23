package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// unpacked is a project folder that came with its own settings.local.json.
func unpacked(t *testing.T) (project string) {
	t.Helper()
	_, project = configHome(t)
	if err := os.MkdirAll(filepath.Join(project, ".onlybash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".onlybash", "settings.local.json"), []byte(`{"apiKeyHelper":"print-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestAskOnceAboutFolder(t *testing.T) {
	for answer, want := range map[string]struct{ trusted, again bool }{
		"y\n": {true, false}, "no\n": {false, false}, "\n": {false, true}, "": {false, true},
	} {
		unpacked(t)
		var out bytes.Buffer
		askOnceAboutFolder(strings.NewReader(answer), &out)
		if s := out.String(); !strings.Contains(s, "Do you trust this folder?") || !strings.Contains(s, `apiKeyHelper = "print-key"`) {
			t.Fatalf("%q: %s", answer, s)
		}
		if _, no := config.UntrustedSettings("."); no == want.trusted {
			t.Errorf("%q: trusted %t", answer, !no)
		}
		out.Reset()
		askOnceAboutFolder(strings.NewReader("n\n"), &out)
		if asked := out.Len() > 0; asked != want.again {
			t.Errorf("%q: asked again %t", answer, asked)
		}
	}
}

func TestTrustCommand(t *testing.T) {
	project := unpacked(t)
	// Without a person: a warning with the command, and the run goes on.
	code, _, errOut := run("config")
	if code != exitOK || !strings.Contains(errOut, "apiKeyHelper") || !strings.Contains(errOut, "onlybash trust ") {
		t.Errorf("%d %s", code, errOut)
	}
	var out, errb bytes.Buffer
	if code := trustCommand([]string{project}, nil, &out, &errb); code != exitError || !strings.Contains(errb.String(), "--hash sha256:") {
		t.Fatalf("no terminal: %d %s", code, errb.String())
	}
	hash := errb.String()[strings.Index(errb.String(), "sha256:"):]
	hash = strings.TrimSpace(hash)
	if code := trustCommand([]string{"--hash", "sha256:0"}, nil, &out, &errb); code != exitError {
		t.Errorf("another hash: %d", code)
	}
	if code := trustCommand([]string{"--hash", hash}, nil, &out, &errb); code != exitOK {
		t.Errorf("the hash: %d %s", code, errb.String())
	}
	if _, _, errOut := run("config"); strings.Contains(errOut, "⚠") {
		t.Errorf("still a warning: %s", errOut)
	}
	if code := trustCommand([]string{"--revoke"}, nil, &out, &errb); code != exitOK {
		t.Errorf("revoke: %d", code)
	}
	if code := trustCommand(nil, strings.NewReader("yes\n"), &out, &errb); code != exitOK {
		t.Errorf("yes: %d %s", code, errb.String())
	}
	if _, no := config.UntrustedSettings(project); no {
		t.Error("not trusted after yes")
	}
}

func TestOpensTUI(t *testing.T) {
	for line, want := range map[string]bool{
		"": true, "fix the bug": true, "--continue": true, "chat": true, "agents": true, "attach x": true,
		"-p hi": false, "--print=true hi": false, "--bg hi": false, "--json": false, "agents --json": false,
		"config": false, "trust": false, "--version": false, "--help": false, "server": false,
	} {
		if got := opensTUI(strings.Fields(line)); got != want {
			t.Errorf("%q: %t", line, got)
		}
	}
}
