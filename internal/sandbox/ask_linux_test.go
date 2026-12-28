package sandbox

import (
	"os"
	"strings"
	"testing"
)

// What real programs say of a closed path is found.
func TestConfinedAsk(t *testing.T) {
	b := newBox(t, 0, func(r string, c *Confinement) {
		for f, text := range map[string]string{"Notes/a": "secret", "Reports/r": "report", "env": "secret"} {
			if i := strings.IndexByte(f, '/'); i > 0 {
				if err := os.MkdirAll(r+"/"+f[:i], 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(r+"/"+f, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c.AllowWrite = []string{r + "/Reports"}
		c.Ask = []AskPath{{Path: r + "/Notes"}, {Path: r + "/Reports", Write: true}, {Path: r + "/env"}}
	})
	closed := []string{b.root + "/Notes", b.root + "/Reports", b.root + "/env"}
	b.works("cat ../Reports/r")
	for command, want := range map[string]string{
		"cat ../Notes/a": "/Notes", "cat " + b.root + "/Notes/a": "/Notes", "ls ../Notes": "/Notes", "cd ../Notes": "/Notes", "echo x > ../Notes/new": "/Notes",
		"echo x > ../Reports/r": "/Reports", "touch " + b.root + "/Reports/new": "/Reports", "cat ../env": "/env", "cat " + b.root + "/env": "/env", "cat ../other/none": "",
	} {
		out := b.run(command)
		if strings.Contains(out.Stdout, "secret") {
			t.Errorf("%s: %s", command, out.Stdout)
		}
		got := strings.Join(NamesClosed(closed, b.ws, out.Stdout+"\n"+out.Stderr), ",")
		if strings.TrimPrefix(got, b.root) != want {
			t.Errorf("%s: named %q, want %q: exit %d %s%s", command, got, want, out.ExitCode, out.Stdout, out.Stderr)
		}
	}
}
