package sandbox

import (
	"strings"
	"testing"
)

func TestPlanAsk(t *testing.T) {
	r := tree(t, "ws/dist/a=x", "ws/x=x", "h/Notes/a=n", "h/Notes/cache/", "h/Reports/r=r", "h/env=e", "h/other=o")
	h := r + "/h"
	c := write(r + "/ws")
	c.AllowWrite = []string{h + "/Notes/cache", h + "/Reports"}
	c.Ask = []AskPath{{Path: h + "/Notes"}, {Path: h + "/Reports", Write: true}, {Path: h + "/env"}, {Path: r + "/ws/dist", Lenient: true}, {Path: r + "/ws/none", Lenient: true}, {Path: h + "/none"}}
	p := mustPlan(t, c)
	wantAccess(t, p, map[string]Access{
		h + "/Notes/a": AccessHidden, h + "/Notes/cache/x": AccessHidden, h + "/Reports/r": AccessRead, h + "/env": AccessHidden,
		h + "/other": AccessRead, r + "/ws/dist/a": AccessHidden, r + "/ws/x": AccessWrite,
	})
	if got := mustPlan(t, c.forFiles()).Access(h + "/Notes/a"); got != AccessRead {
		t.Errorf("the file tools: %v", got)
	}

	// The folder a command works in stays readable, also when it is named.
	c = write(r + "/ws")
	c.Ask = []AskPath{{Path: r, Lenient: true}}
	wantAccess(t, mustPlan(t, c), map[string]Access{r + "/ws/x": AccessRead, h + "/other": AccessHidden})
	c.Ask = []AskPath{{Path: r + "/ws"}}
	wantAccess(t, mustPlan(t, c), map[string]Access{r + "/ws/x": AccessRead, h + "/other": AccessRead})

	// allowRead opens a path for reading; denyRead and the logins stay.
	c = write(r + "/ws")
	c.Ask, c.AllowRead = []AskPath{{Path: h + "/Notes"}}, []string{h + "/Notes/a"}
	wantAccess(t, mustPlan(t, c), map[string]Access{h + "/Notes/a": AccessRead, h + "/Notes/cache": AccessHidden})

	// One that cannot be protected is refused, a project's is passed over.
	c = write(r + "/ws")
	c.Ask = []AskPath{{Path: r + "/ws/none"}}
	if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), "filesystem.ask") {
		t.Errorf("a missing path in a writable folder: %v", err)
	}
	c.Backend = BackendLandlock
	c.Ask = []AskPath{{Path: h + "/Notes"}}
	if _, err := c.Plan(); err == nil {
		t.Error("landlock takes it")
	}
	c.Ask[0].Lenient = true
	if _, err := c.Plan(); err != nil {
		t.Errorf("a project stops every command: %v", err)
	}
}

func TestNamesClosed(t *testing.T) {
	posixOnly(t)
	r := tree(t, "ws/", "Notes/a=n", "env=e", "My Notes/a=n")
	symlink(t, r+"/Notes", r+"/link")
	closed := []string{r + "/Notes", r + "/env", r + "/My Notes", r + "/link"}
	for out, want := range map[string]string{
		"cat: " + r + "/Notes/a: Permission denied":                             "Notes",
		"ls: cannot open directory '" + r + "/Notes': Permission denied":        "Notes",
		"bash: line 1: ../Notes/x: Read-only file system":                       "Notes",
		"PermissionError: [Errno 13] Permission denied: '" + r + "/My Notes/a'": "My Notes",
		"Error: EACCES: permission denied, open '" + r + "/link/a'":             "link",
		"cat: " + r + "/Notes/a: No such file or directory":                     "Notes",
		"cat: " + r + "/Notes/zz: No such file or directory":                    "",
		"cat: " + r + "/Notes2/a: Permission denied":                            "",
		"cat: " + r + "/other: Permission denied":                               "",
		"reading " + r + "/Notes/a":                                             "",
		r + "/Notes/a\nPermission denied":                                       "",
	} {
		var short []string
		for _, p := range NamesClosed(closed, r+"/ws", out) {
			short = append(short, strings.TrimPrefix(p, r+"/"))
		}
		if got := strings.Join(short, ","); got != want {
			t.Errorf("%s: %q, want %q", out, got, want)
		}
	}
	if got := NamesClosed([]string{r + "/ws"}, r+"/ws", "cat: x/y: Permission denied\ntouch: a: Permission denied"); len(got) != 0 {
		t.Errorf("another refusal in the folder itself: %v", got)
	}
}
