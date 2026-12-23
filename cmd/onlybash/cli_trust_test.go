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
		mayStart(".", false, strings.NewReader(answer), &out)
		if s := out.String(); !strings.Contains(s, "Do you trust this folder?") || !strings.Contains(s, `apiKeyHelper = "print-key"`) {
			t.Fatalf("%q: %s", answer, s)
		}
		if _, no := config.UntrustedSettings("."); no == want.trusted {
			t.Errorf("%q: trusted %t", answer, !no)
		}
		out.Reset()
		mayStart(".", false, strings.NewReader("n\n"), &out)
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

func TestStartOf(t *testing.T) {
	for line, want := range map[string]startKind{
		"": startsClient, "fix the bug": startsClient, "--continue": startsClient, "chat": startsClient, "agents": startsClient, "attach x": startsClient,
		"-p hi": startsNothing, "--print=true hi": startsNothing, "--json": startsNothing, "agents --json": startsNothing,
		"config": startsNothing, "trust": startsNothing, "--version": startsNothing, "--help": startsNothing, "server": startsNothing,
		"--bg hi": startsBackground, "--bg --json hi": startsBackground, "chat --background": startsBackground, "--print=0 --bg=1 hi": startsBackground,
		"--bg=false hi": startsClient, "--bg --help": startsNothing, "-- --bg": startsClient,
	} {
		if got := startOf(strings.Fields(line)); got != want {
			t.Errorf("%q: %d", line, got)
		}
	}
}

// In a git repository nothing starts without a yes, and the yes is asked for
// once.
func TestMayStartInRepository(t *testing.T) {
	_, project := configHome(t)
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, background := range []bool{false, true} {
		var out bytes.Buffer
		if ok, _ := mayStart(".", background, nil, &out); ok || !strings.Contains(out.String(), "onlybash trust ") {
			t.Errorf("nobody to ask: %t %s", ok, out.String())
		}
		for _, answer := range []string{"n\n", "\n", ""} {
			out.Reset()
			if ok, _ := mayStart(".", background, strings.NewReader(answer), &out); ok || !strings.Contains(out.String(), "nothing was started") {
				t.Errorf("%q: %t %s", answer, ok, out.String())
			}
		}
	}
	if code, _, errOut := run("--bg", "hi"); code != exitError || !strings.Contains(errOut, "onlybash trust ") {
		t.Errorf("--bg: %d %s", code, errOut)
	}
	var out bytes.Buffer
	if ok, _ := mayStart(".", false, strings.NewReader("y\n"), &out); !ok {
		t.Fatal(out.String())
	}
	out.Reset()
	if ok, _ := mayStart(".", true, nil, &out); !ok || out.Len() > 0 {
		t.Errorf("asked again: %t %s", ok, out.String())
	}
	if code := trustCommand(nil, nil, &out, &out); code != exitOK || !strings.Contains(out.String(), "already") {
		t.Errorf("%d %s", code, out.String())
	}
}

// Outside git --bg needs an answer too; a no is one.
func TestBackgroundOutsideGit(t *testing.T) {
	unpacked(t)
	var out bytes.Buffer
	if ok, _ := mayStart(".", true, nil, &out); ok || !strings.Contains(out.String(), "onlybash trust ") {
		t.Errorf("nobody to ask: %t %s", ok, out.String())
	}
	if ok, _ := mayStart(".", false, nil, &out); !ok {
		t.Error("a start without a terminal to ask on stopped")
	}
	if ok, _ := mayStart(".", true, strings.NewReader("n\n"), &out); !ok {
		t.Error("a no stopped the start")
	}
	if ok, _ := mayStart(".", true, nil, &out); !ok {
		t.Error("asked again after a no")
	}
}

// In the home folder a yes ends with the session.
func TestHomeFolderSession(t *testing.T) {
	project := unpacked(t)
	t.Setenv("HOME", project)
	t.Setenv("USERPROFILE", project)
	var out bytes.Buffer
	ok, done := mayStart(".", false, strings.NewReader("y\n"), &out)
	if _, no := config.UntrustedSettings("."); !ok || no {
		t.Fatalf("not trusted in the session: %s", out.String())
	}
	done()
	if _, no := config.UntrustedSettings("."); !no {
		t.Error("trusted after the session")
	}
	if code := trustCommand(nil, strings.NewReader("y\n"), &out, &out); code != exitError {
		t.Errorf("onlybash trust kept an answer: %d", code)
	}
}
