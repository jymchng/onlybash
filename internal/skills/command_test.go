package skills

import "testing"

func TestCommandName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/hepl": "hepl", "  /cd docs ": "cd", "/plug:skill\targ": "plug:skill", "/a\nb": "a", "/7": "7",
		"/var/log/syslog is full": "", "/tmp/": "", "/": "", "/ x": "", "/-- a comment": "", "/*": "",
		"say /hepl": "", "": "", "//x": "",
	} {
		if got, ok := CommandName(in); got != want || ok != (want != "") {
			t.Errorf("CommandName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if name, args := CutCommand(" /x\n a b "); name != "/x" || args != "a b" {
		t.Errorf("CutCommand = %q, %q", name, args)
	}
}
