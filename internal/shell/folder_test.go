package shell

import "testing"

func TestRefusesFolder(t *testing.T) {
	for _, c := range []struct {
		path, dir string
		refuses   bool
	}{
		{"cmd.exe", `\\server\share\project`, true},
		{"CMD.EXE", `//server/share`, true},
		{"cmd.exe", `C:\project`, false},
		{`C:\Program Files\Git\bin\bash.exe`, `\\server\share`, false},
		{"/bin/sh", "//tmp", false},
	} {
		if got := RefusesFolder(c.path, c.dir); (got != "") != c.refuses {
			t.Errorf("%s in %s: %q", c.path, c.dir, got)
		}
	}
}
