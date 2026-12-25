package runtime

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// runsRm are lines that run rm x, and that a deny or an ask rule for rm stops.
var runsRm = strings.Split(`sudo rm x
sudo -u name rm x
sudo -nu name rm x
sudo --user name -n -- rm x
sudo --user=name FOO=1 rm x
sudo env FOO=1 nice rm x
sudo -E timeout -k 5 10 rm x
/usr/bin/sudo rm x
doas -u name rm x
env rm x
env -i A=1 B=2 rm x
env -u A --chdir /tmp rm x
env - rm x
env -S 'A=1 rm x'
env -S'rm x'
env --split-string='rm x'
/usr/bin/env rm x
/usr/bin/nice -n 5 rm x
nice --adjustment 5 rm x
timeout --signal KILL 5 rm x
timeout -vk 5 10 rm x
gtimeout 5 rm x
exec rm x
exec -a name rm x
setsid -w rm x
ionice -c 3 rm x
ionice -c3 -n 7 rm x
flock f rm x
flock -w 5 f rm x
flock f -c 'rm x'
chrt -f 5 rm x
taskset -c 0 rm x
watch rm x
watch -n 5 'ls; rm x'
strace -f -o log rm x
caffeinate -t 5 rm x
unbuffer rm x
coproc rm x
busybox rm x
busybox sh -c 'rm x'
ls | xargs -n1 rm x
ls | xargs -n 1 -P 4 rm x
ls | xargs -0 -I{} rm x {}
ls | xargs --max-args 1 rm x
ls | xargs -r sudo rm x
ls | parallel -j 4 rm x
ls | parallel 'rm x {}'
find . -exec rm x {} +
find . -name a -execdir rm x {} \;
find . -ok rm x \;
find . -exec ls {} \; -okdir sudo rm x \;
find . -exec sh -c 'rm x "$1"' _ {} \;
sh -c 'rm x'
bash -c "ls && rm x"
bash -lc 'rm x'
/bin/bash -eo pipefail -c 'rm x'
bash -c -e 'rm x'
sh -c 'sh -c "rm x"'
sh -c "rm x $f"
eval rm x
eval 'ls; rm x'
eval "sudo rm x"
su -c 'rm x' name
su name -lc 'rm x'
runuser -u name -- rm x
echo "$(sudo rm x)"
for f in a; do sudo rm x; done
sudo --login rm x
FOO=1 sudo -n --user n rm x
env -u A -C /tmp -S 'rm x'
env --chdir=/tmp rm x
xargs -d '\n' rm x
xargs -a list -P 4 -I {} rm x {}
xargs --arg-file list --delimiter , rm x
eval "ls; rm x"
watch --interval 5 rm x
watch -x rm x
flock --timeout 5 f rm x
flock -x -w5 f sh -c 'rm x'
\rm x
sudo "rm" x`, "\n")

// notRm only mention rm, or cannot be read.
var notRm = strings.Split(`sudo ls rm x
sudo -u rm ls
env A=rm ls
sudo grep rm x
xargs -n1 grep rm x
xargs -I rm echo x
command -v rm
/usr/bin/command -v rm
flock rm ls
timeout 5 ls rm
watch ls rm
find . -name rm
find . -exec grep rm {} +
find rm -delete
sh rm x
sh script -c 'rm x'
sh -c "$c"
eval "$c"
echo sudo rm x
sudo /bin/rm x
npx rm x
docker exec box rm x`, "\n")

// What sudo, env, a shell and the like run is under the deny and ask rules,
// and under a hook's if; an allow rule never sees through them.
func TestRulesSeeInsideRunners(t *testing.T) {
	root := t.TempDir()
	stops := func(line string) (deny, ask, allow, hook bool) {
		rules := []string{"Bash(rm *)"}
		d, _ := (&PermissionRules{Deny: rules}).decide("bash", line, root)
		a, _ := (&PermissionRules{Ask: rules}).decide("bash", line, root)
		w, _ := (&PermissionRules{Allow: rules}).decide("bash", line, root)
		input, _ := json.Marshal(map[string]string{"command": line})
		return d == ruleDeny, a == ruleAsk, w == ruleAllow, HookRuleMatches(rules[0], "bash", input, root)
	}
	for _, line := range runsRm {
		if deny, ask, allow, hook := stops(line); !deny || !ask || !hook || allow && withoutWrappers(line) == "" {
			t.Errorf("%s: deny %t, ask %t, allow %t, hook %t", line, deny, ask, allow, hook)
		}
	}
	for _, line := range notRm {
		if deny, ask, _, _ := stops(line); deny || ask {
			t.Errorf("%s: deny %t, ask %t, want neither", line, deny, ask)
		}
	}
}

func TestRulesForTheRunnersThemselves(t *testing.T) {
	for rule, line := range map[string]string{
		"Bash(sudo *)":              "ls && sudo -u name rm x",
		"Bash(env *)":               "sudo env A=1 rm x",
		"Bash(nice *)":              "sudo nice rm x",
		"Bash(xargs *)":             "ls | xargs -n1 rm",
		"Bash(find *)":              "sudo find . -delete",
		"Bash(git push *)":          "sudo -u name git push origin main",
		"Bash(sh *)":                "sudo sh -c 'ls'",
		`Bash(git commit -m "a b")`: `sudo git commit -m "a b"`,
	} {
		if d, _ := (&PermissionRules{Deny: []string{rule}}).decide("bash", line, "/p"); d != ruleDeny {
			t.Errorf("%s does not stop %s", rule, line)
		}
	}
}

// Rules for files see the same commands.
func TestFileRulesSeeInsideRunners(t *testing.T) {
	root := t.TempDir()
	for line, rule := range map[string]string{
		"sudo cat .env":                   "Read(./.env)",
		"sudo -u name env A=1 cat .env":   "Read(./.env)",
		"xargs -n1 grep x .env":           "Read(./.env)",
		"bash -c 'cd sub && cat ../.env'": "Read(./.env)",
		"sh -c 'sort < .env'":             "Read(./.env)",
		"find . -exec cp .env {} \\;":     "Read(./.env)",
		"ls | sudo tee .env":              "Edit(./.env)",
		"sudo sh -c 'echo x >> .env'":     "Edit(./.env)",
		"env rm .env":                     "Edit(./.env)",
	} {
		if d, _ := (&PermissionRules{Deny: []string{rule}}).decide("bash", line, root); d != ruleDeny {
			t.Errorf("%s does not stop %s", rule, line)
		}
	}
}

// "Don't ask again" for a shell is not an answer about what an ask rule names.
func TestAnswerForAShellIsNotForWhatItRuns(t *testing.T) {
	r, m, root := &PermissionRules{Ask: []string{"Bash(rm *)"}}, NewModes(), t.TempDir()
	m.allow("s", "bash:sh")
	line := "sh -c 'rm x'"
	if r.answered(m, "s", line, root) {
		t.Error("an answer for sh commands covers rm")
	}
	keys, scope := ruleKeys(permExec, "bash", line, root)
	if keys, _ = r.askedKeys(line, root, keys, scope); len(keys) != 1 || keys[0] != exactLine+line {
		t.Errorf("offered %q, want exactly this line", keys)
	}
}

func TestLongLinesOfRunnersAreReadFast(t *testing.T) {
	r := &PermissionRules{Deny: []string{"Bash(rm *)"}}
	for _, word := range []string{"sudo ", "eval ", "sh -c ", "xargs -n1 ", "find -exec "} {
		start := time.Now()
		r.decide("bash", strings.Repeat(word, 5000)+"ls", "/p")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: %s", word, d)
		}
	}
}

// Allow rules look past what Claude Code's documentation lists, and no more.
func TestAllowRulesLookPastWrappers(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		rule, line string
		want       bool
	}{
		{"npm test *", "timeout 30 npm test", true},
		{"npm test", "timeout -k 5 -s KILL 1.5m npm test", true},
		{"npm test *", "NODE_ENV=test npm test --a", true},
		{"npm test *", "NODE_ENV=test time -p nice -n 5 nohup npm test", true},
		{"npm test *", "stdbuf -oL -e 0 command npm test && builtin npm test", true},
		{"npm test *", "noglob npm test", true},
		{"npm run *", "npm run", true},
		{"npm run *", "npm install", false},
		{"npm run *", "npm running", false},
		{"grep *", "ls | xargs grep pattern", true},
		{"grep *", "ls | timeout 5 xargs grep pattern", true},
		{"grep *", "ls | xargs -n1 grep pattern", false},
		{"rm *", "ls | xargs rm", false},
		{"sed *", "ls | xargs sed -i s/a/b/", false},
		{"sort *", "ls | xargs sort", false},
		{"find *", "ls | xargs find", false},
		{"npm *", "ls | xargs npm", false},
		{"npm test *", "NODE_OPTIONS=--require=./x npm test", false},
		{"npm test *", "PATH=. npm test", false},
		{"npm test *", "NODE_ENV=$(x) npm test", false},
		{"npm test *", "timeout 5 PATH=. npm test", false},
		{"npm test *", "time -o f npm test", false},
		{"npm test *", "timeout 30 npm test; make", false},
		{"npm test *", "timeout $X npm test", false},
		{"npm test *", "command -v npm test", false},
		{"npm test *", "nocorrect npm test", false},
		{"npm test *", "env npm test", false},
		{"npm test *", "sudo npm test", false},
		{"npm test *", "npx npm test", false},
		{"npm test *", "/usr/bin/timeout 5 npm test", false},
		{"find *", "timeout 5 find . -delete", false},
		{"find *", "nice find . -exec rm {} +", false},
		{"watch *", "nice watch rm x", false},
		{"rm *", "timeout 5 sudo rm x", false},
		{"rm *", "timeout 5 sh -c 'rm x'", false},
	} {
		d, _ := (&PermissionRules{Allow: []string{"Bash(" + c.rule + ")"}}).decide("bash", c.line, root)
		if got := d == ruleAllow; got != c.want {
			t.Errorf("allow %s for %s: %t, want %t", c.rule, c.line, got, c.want)
		}
	}
}
