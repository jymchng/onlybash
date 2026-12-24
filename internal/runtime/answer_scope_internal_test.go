package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// What "don't ask again this session" covers after one line (card #347).
// Only the permission check runs, never a line.
func TestSessionAnswerCoversWhatItSays(t *testing.T) {
	t.Setenv("PATH", "")
	const exactly = "exactly this command"
	for _, c := range []struct {
		cmd, shows    string
		covers, still []string
	}{
		// Programs that read: a variable or a redirection made them ask.
		{`rg foo "$F"`, "`rg` commands", []string{"rg bar $F", "rg bar src", `rg bar "$D/x"`},
			[]string{"rg --pre ./x foo", "rg --pre=./x foo", "rg --unknown foo", "rg {--pre,./x} foo", `rg "$_" foo`, "rg $F--pre=./x foo", "rg.exe --pre ./x foo"}},
		{`sort "$F"`, "`sort` commands", []string{"sort -u $F"}, []string{"sort --compress-program=./x f", "sort -o out f"}},
		{`find "$D" -name a`, "`find` commands", []string{`find "$D" -type f`}, []string{"find . -exec ./x", "find . -delete", "find . -fprint out", "find . {-delete,}"}},
		{`sed -n 1p "$F"`, "`sed` commands", []string{`sed -n 1,5p "$F"`}, []string{"sed '1e ./x' f", "sed 'w out' f", "sed -i s/a/b/ f"}},
		{`fd a "$D"`, "`fd` commands", nil, []string{"fd -x ./x"}},
		{`git log "$F"`, "`git log` commands", []string{"git log -p $F"}, []string{"git log --output=out", "git log --ext-diff"}},
		{`git diff "$F"`, "`git diff` commands", nil, []string{"git diff --ext-diff", "git diff --output out"}},
		{`git grep a "$F"`, "`git grep` commands", nil, []string{"git grep -O./x a"}},
		{`go vet "$F"`, "`go vet` commands", nil, []string{"go vet -vettool=./x ./...", "go vet -toolexec ./x ."}},
		{"cd /tmp && rg foo", "`cd` commands", []string{"cd /tmp && rg bar"}, []string{"cd /tmp && rg --pre=./x foo"}},
		// The line itself had such an option, or a word that may become one.
		{"rg --pre ./x foo", exactly, nil, []string{"rg --pre ./y foo", "rg foo $F"}},
		{"rg foo *", exactly, nil, []string{"rg --pre ./x foo"}},
		{`awk 'BEGIN{system("./x")}'`, exactly, nil, []string{`awk 'BEGIN{system("./y")}'`}},
		{"git config a.b c", exactly, nil, []string{"git config core.pager ./x"}},
		{"git rebase main", exactly, nil, []string{"git rebase --exec ./x main"}},
		{"go env -w A=1", exactly, nil, []string{"go env -w GOFLAGS=-toolexec=./x"}},
		// Options before the subcommand.
		{"git -C web status", "`git -C web status` commands", []string{"git -C web status -s"},
			[]string{"git -c core.pager=./x log", "git -C web push", "git -C web -c core.pager=./x status", "git -C ../x status"}},
		{"git -C web log", "`git -C web log` commands", []string{"git -C web log -5"}, []string{"git -C web log --output=out"}},
		{"git --no-pager push", "`git --no-pager push` commands", nil, []string{"git --no-pager rebase main"}},
		{"git -c a.b=c log", exactly, nil, []string{"git -c core.pager=./x log"}},
		{"npm --prefix web test", "`npm --prefix web test` commands", nil, []string{"npm --prefix web exec x"}},
		// What runs its arguments.
		{"timeout 5 go test ./a", "`timeout go test` commands", []string{"timeout 60 go test ./b"}, []string{"timeout 5 ./x", "timeout 5 make", "go test ./a"}},
		{"ls | xargs grep foo", "`xargs grep` commands", []string{"ls | xargs grep bar"}, []string{"ls | xargs ./x", "ls | xargs -n1 grep foo", "ls | xargs rg foo"}},
		{"ls | xargs rg foo", exactly, nil, []string{"ls | xargs rg bar"}},
		{"nice make", "`nice make` commands", nil, []string{"nice ./x"}},
		{"timeout 5 rg --pre=./x foo", exactly, nil, []string{"timeout 5 rg --pre=./y foo"}},
		{"command -v go", "`command -v` commands", []string{"command -v npm"}, []string{"command ./x"}},
		{"env A=1 make", exactly, nil, []string{"env ./x"}},
		{"watch ls", exactly, nil, []string{"watch ./x"}},
		{"sudo ls", exactly, nil, []string{"sudo ./x"}},
		// Options that name a program.
		{"tar -tf a.tar", "`tar` commands", []string{"tar -xzf a.tar -C out", "tar czf a.tgz f", "tar --exclude=x -cf a.tar f"},
			[]string{"tar -xf a.tar --to-command=./x", "tar -xf a.tar --to-c=./x", "tar -cf a.tar -I ./x f", "tar cIf ./x a.tar f", "tar -cf a --checkpoint-action=exec=./x f"}},
		{"git fetch origin", "`git fetch` commands", []string{"git fetch --all", "git fetch origin $B"},
			[]string{"git fetch --upload-pack=./x origin", "git fetch --upload-pa ./x origin", "git fetch --upload{-pack=./x,} origin", `git fetch $'\x2d-upload-pack=./x' o`}},
		{"git push origin a", "`git push` commands", []string{"git push -u origin $B:main"}, []string{"git push --receive-pack=./x origin", "git push --exec ./x o"}},
		{"go test ./...", "`go test` commands", []string{"go test -run=^$ ./a", "go test -race $P"}, []string{"go test -exec ./x .", "go test --toolexec=./x ."}},
		// As before.
		{"make", "`make` commands", []string{"make x"}, nil},
		{"python3 a.py", "`python3` commands", []string{"python3 b.py"}, nil},
		{"git commit -m a", "`git commit` commands", []string{"git commit -m '{x} $_'"}, nil},
		{"git branch x", "`git branch` commands", []string{"git branch y"}, nil},
		{"git add *", "`git add` commands", []string{"git add -A"}, nil},
	} {
		cfg, _, asked := asking(t, "Yes, and don't ask again for")
		cfg.Agent = &core.Agent{Sandbox: core.SandboxConfig{Network: true}}
		if !permitTool(cfg, permExec, "bash", c.cmd) || len(*asked) != 1 {
			t.Errorf("%s: asked %d times", c.cmd, len(*asked))
			continue
		}
		if got, want := (*asked)[0].Options[1].Label, "Yes, and don't ask again for "+c.shows+" this session"; got != want {
			t.Errorf("%s: %q, want %q", c.cmd, got, want)
		}
		for _, cmd := range append(c.covers, c.cmd) {
			if n := len(*asked); !permitTool(cfg, permExec, "bash", cmd) || len(*asked) != n {
				t.Errorf("after %s: %s asks", c.cmd, cmd)
			}
		}
		cfg.Ask = nil
		for _, cmd := range c.still {
			if permitTool(cfg, permExec, "bash", cmd) {
				t.Errorf("after %s: %s runs unasked", c.cmd, cmd)
			}
		}
	}
}

// The prompt says so where an answer covers less than the program can do.
func TestAnswerSaysWhatItLeavesOut(t *testing.T) {
	t.Setenv("PATH", "")
	for cmd, want := range map[string]bool{`rg foo "$F"`: true, `git log "$F"`: true, "git -C web log": true, "timeout 5 sort f": true,
		"make": false, "go test": false, "git branch x": false, "rg --pre=./x foo": false, "cd /tmp && ls": false} {
		cfg, _, asked := asking(t, "No")
		permitTool(cfg, permExec, "bash", cmd)
		if got := (*asked)[0].Options[1].Description != ""; got != want {
			t.Errorf("%s: %+v", cmd, (*asked)[0].Options[1])
		}
	}
}

// Rules with * from the settings, also those saved from an earlier prompt.
// find and the runners are as in
// https://code.claude.com/docs/en/permissions.md#exec-wrappers-and-find-actions,
// read 2026-12-24.
func TestRuleWithStarLeavesOut(t *testing.T) {
	t.Setenv("PATH", "")
	for _, c := range []struct {
		rule, cmd string
		want      bool
	}{
		{"Bash(find *)", "find . -name *.go", true},
		{"Bash(find *)", "find . -exec ./x", false},
		{"Bash(find:*)", "find . -fprint out", false},
		{"Bash(find:*)", "find . '-delete'", false},
		{"Bash(find *)", "find . -files0-from f", false},
		{"Bash(find build -name a -delete)", "find build -name a -delete", true},
		{"Bash(find build -delete && npm run *)", "find build -delete && npm run x", true},
		{"Bash(watch *)", "watch ls", false},
		{"Bash(watch ls)", "watch ls", true},
		{"Bash(setsid *)", "setsid ./x", false},
		{"Bash(flock *)", "flock f ./x", false},
		{"Bash(git fetch:*)", "git fetch origin", true},
		{"Bash(git fetch:*)", "git fetch --upload-pack=./x origin", false},
		{"Bash(git push:*)", "git push -u origin $B:main", true},
		{"Bash(git push *)", "git push --receive-pack ./x origin", false},
		{"Bash(git *)", "git -C web push --exec=./x origin", false},
		{"Bash(git push --exec=./x origin)", "git push --exec=./x origin", true},
		{"Bash(git log * main)", "git log --output=f main", true}, // in Claude Code's table
		{"Bash(rg *)", "rg --pre=./x foo", true},                  // the person's own words
		{"Bash", "find . -exec ./x", true},
		{"Bash(*)", "watch ls", true},
	} {
		if got, _ := (&PermissionRules{Allow: []string{c.rule}}).decide("bash", c.cmd, "/proj"); (got == ruleAllow) != c.want {
			t.Errorf("%s on %s: %v, want %v", c.rule, c.cmd, got == ruleAllow, c.want)
		}
	}
}

// The rule offered for the project is for the line when a prefix would say
// too little.
func TestSavedRuleForAnOption(t *testing.T) {
	t.Setenv("PATH", "")
	for cmd, want := range map[string]string{
		"git diff --ext-diff": "Bash(git diff --ext-diff)", "git push --exec=./x o": "Bash(git push --exec=./x o)", "git push o": "Bash(git push:*)",
		"go vet -vettool=./x .": "Bash(go vet -vettool=./x .)", "timeout 5 make": "Bash(timeout 5 make)", "nice make": "Bash(nice make)",
	} {
		cfg, store, _ := asking(t, alwaysInProject)
		cfg.Agent = &core.Agent{Sandbox: core.SandboxConfig{Network: true}}
		if !permitTool(cfg, permExec, "bash", cmd) || len(store.saved) != 1 || store.saved[0] != want {
			t.Errorf("%s saves %q, want %q", cmd, store.saved, want)
		}
	}
}
