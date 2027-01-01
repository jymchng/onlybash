package tui

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// written makes files and returns their paths.
func written(t *testing.T, dir string, names ...string) (paths []string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// markOf drops a file and says whether it has a mark, and what was said.
func markOf(t *testing.T, m *model, path string) (bool, string) {
	t.Helper()
	m.input.Reset()
	m.history, m.toast = nil, ""
	*m = drop(t, *m, path)
	return len(m.filesIn(m.input.Value())) > 0, noticesOf(*m) + m.toast
}

// With the sandbox on, the usual places of keys and sign-ins stay here, as
// they are hidden from commands.
func TestHiddenLoginsStayHere(t *testing.T) {
	m, h := marksModel(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	secret := written(t, home, ".ssh/id_rsa", ".ssh/config", ".ssh/more/x.pub", ".aws/credentials", ".aws/sso/a", ".vault-token", ".claude/.credentials.json")
	public := written(t, home, ".ssh/id_rsa.pub", ".ssh/known_hosts", "Documents/x", ".awsome/x")
	settings := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, want bool, paths ...string) {
		t.Helper()
		for _, p := range paths {
			if got, said := markOf(t, &m, p); got != want || !want && !strings.Contains(said, "The sandbox settings hide it.") {
				t.Errorf("%s: %s has a mark: %v, want %v; %s", what, p, got, want, said)
			}
		}
	}
	on := func(more string) string { return `{"sandbox":{"mode":"workspace-write"` + more + `}}` }

	settings(`{}`)
	check("no sandbox", true, secret...)
	mark := m.input.Value()
	settings(on(""))
	if said := sendsNothing(t, &m, h, mark); !strings.Contains(said, "The sandbox settings hide it.") {
		t.Errorf("on Enter: %s", said)
	}
	check("sandbox", false, secret...)
	check("sandbox", true, public...)
	if goruntime.GOOS != "windows" {
		link, folder := filepath.Join(t.TempDir(), "notes.txt"), filepath.Join(t.TempDir(), "keys")
		if err := os.Symlink(secret[0], link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(secret[0]), folder); err != nil {
			t.Fatal(err)
		}
		check("a link", false, link, filepath.Join(folder, "id_rsa"))
		check("a link", true, filepath.Join(folder, "id_rsa.pub"))
	}
	settings(on(`,"filesystem":{"allowRead":["~/.aws/sso","~/.vault-token"]}`))
	check("allowRead", true, secret[4], secret[5])
	check("allowRead", false, secret[0], secret[3])
	settings(on(`,"filesystem":{"denyRead":["~/.ssh"]}`))
	check("denyRead", false, public[0])
	settings(on(`,"credentials":{"preset":"none"}`))
	check("no preset", true, secret...)
}

// What OnlyBash keeps for itself stays here, and the person is told why; what
// a person or an agent wrote into its folder goes.
func TestOnlyBashsOwnFilesStayHere(t *testing.T) {
	m, h := marksModel(t)
	home := os.Getenv("ONLYBASH_HOME")
	own := written(t, home, "settings.json", "history.jsonl", "daemon.log", "daemon.log.1", "daemon/state.json", "daemon/stderr", "debug/1.log", "crashes/1.txt", "last-version.json", "sessions/ses_1/transcript.json", "snapshots/a/HEAD")
	goes := written(t, home, "ONLYBASH.md", "skills/x/SKILL.md", "agents/a.md", "received/1/plan.txt", "sessions/ses_1/workspace/out.txt", "sessions/ses_1/artifact/out.txt")
	if goruntime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "notes.txt")
		if err := os.Symlink(own[0], link); err != nil {
			t.Fatal(err)
		}
		own = append(own, link)
	}
	for _, p := range own {
		if got, said := markOf(t, &m, p); got || !strings.Contains(said, "OnlyBash keeps it for itself") {
			t.Errorf("%s has a mark: %v; %s", p, got, said)
		}
	}
	for _, p := range goes {
		if got, said := markOf(t, &m, p); !got {
			t.Errorf("%s has no mark: %s", p, said)
		}
	}
	if len(h.puts) != 0 {
		t.Errorf("sent %v", h.puts)
	}
}

// The pictures of a prompt that the other computer refused do not wait there
// beside those of the next one: these take their place.
func TestPicturesOfARefusedPrompt(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	h := &fileHost{able: true, refuse: 2}
	o := plainOpts()
	o.Client, o.AgentID, o.SessionID = h.client(t), "agt_1", "ses_1"
	m := pressPaste(t, newModel(o), withPicture(testPNG(t, 9)), "")
	for i := range 4 {
		m.running = true
		_, refused := m.submitTyped("[Image #1] look")().(turnErrMsg)
		if refused != (i < 2) {
			t.Fatalf("prompt %d refused: %v", i+1, refused)
		}
	}
	if len(h.puts) != 4 || h.puts[1] != h.puts[0] || h.puts[2] != h.puts[0] || h.puts[3] == h.puts[0] {
		t.Errorf("sent as %v", h.puts)
	}
}
