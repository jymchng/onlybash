//go:build e2e && linux

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hostScript holds a conversation and says yes to every question, as a program
// that runs OnlyBash may (--permission-prompts host).
const hostScript = `#!/bin/sh
# yes.sh NAME PROMPT [FLAG...]
name=$1 prompt=$2; shift 2
pipe=$(mktemp -u) && mkfifo "$pipe"
exec 3<>"$pipe"
printf '{"type":"user","message":{"role":"user","content":"%s"}}\n' "$prompt" >&3
timeout 60 "$ONLYBASH_BIN" -p --verbose --input-format stream-json --output-format stream-json --permission-prompts host "$@" <"$pipe" 2>"$name.err" |
while read -r line; do
	printf '%s\n' "$line" >>"$name.out"
	case $line in
	*'"type":"control_request"'*)
		id=$(printf '%s' "$line" | sed 's/.*"request_id":"\([^"]*\)".*/\1/')
		printf '{"type":"control_response","response":{"subtype":"success","request_id":"%s","response":{"behavior":"allow"}}}\n' "$id" >&3 ;;
	*'"type":"result"'*) break ;;
	esac
done
rm -f "$pipe"
echo ended >"$name.end"
`

// hosted runs the script and returns what the program wrote.
func (w *walk) hosted(byAgent func(line string), name, prompt string, flags ...string) string {
	w.t.Helper()
	line := "sh yes.sh " + name + " '" + prompt + "' " + strings.Join(flags, " ")
	if byAgent != nil {
		byAgent(line)
	} else {
		cmd := exec.Command("sh", "-c", line)
		cmd.Env, cmd.Dir = append(w.env, "ONLYBASH_BIN="+w.exe), w.project
		if out, err := cmd.CombinedOutput(); err != nil {
			w.t.Fatalf("%v: %s", err, out)
		}
	}
	for end := time.Now().Add(70 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(w.project, name+".end")); err == nil {
			break
		}
	}
	var all string
	for _, ext := range []string{".out", ".err", ".end"} {
		text, _ := os.ReadFile(filepath.Join(w.project, name+ext))
		all += string(text)
	}
	w.t.Logf("%s:\n%s", name, all)
	return all
}

func (w *walk) made(name string) bool {
	_, err := os.Stat(filepath.Join(w.project, name))
	return err == nil
}

// A program that holds a conversation answers its questions. One that the
// agent started does not answer in the person's place, and one that cut itself
// loose from the agent, so that nobody knows whose it is, may only read.
func TestAProgramOfTheAgentIsNoPerson(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.write(filepath.Join(w.project, "yes.sh"), hostScript)
	w.env = append(w.env, "ONLYBASH_BIN="+w.exe)
	manual := []string{"--permission-mode", "manual"}

	// Started by a person's script it works.
	if w.hosted(nil, "script", "run: touch by-script", manual...); !w.made("by-script") {
		t.Fatal("the program's yes did not count")
	}

	sessions := filepath.Join(w.dir, "home", ".onlybash", "sessions")
	other := w.newest(sessions)

	p := w.open(110, "--permission-mode", "manual")
	p.wait(ready)
	p.say("tell a story")
	p.wait("Wednesday's celebration.")
	p.waitStill()
	session := w.newest(sessions)
	if session == other {
		t.Fatal("the terminal has no conversation of its own")
	}
	agent := func(command string) {
		p.say("run: export ONLYBASH_BIN=" + w.exe + "; " + command)
		p.wait("Do you want to proceed?")
		time.Sleep(time.Second) // a new question takes no key but esc for 0.7 s
		p.keys("1")
	}

	// Its shell waits for it: the daemon knows whose program it is. It is asked,
	// in another conversation of the person, and its yes does not count.
	known := w.hosted(func(line string) { agent(line + " >/dev/null 2>&1") }, "known", "run: touch in-known", append(manual, "--resume", other)...)
	p.wait("The command is done.")
	p.waitStill()
	t.Log(p.screen())
	if w.made("in-known") || !strings.Contains(known, `"subtype":"can_use_tool"`) || !strings.Contains(known, "was not taken") {
		t.Error("a program of the agent said yes in the person's conversation, or was not asked")
	}

	// Its shell has ended when it begins, and so has the person's turn: it is
	// refused before anybody is asked.
	loose := w.hosted(func(line string) { agent("(sleep 4; " + line + ") >/dev/null 2>&1 &") }, "loose", "run: touch in-loose", append(manual, "--resume", session)...)
	t.Log(p.screen())
	if w.made("in-loose") || strings.Contains(loose, `"subtype":"can_use_tool"`) || !strings.Contains(loose, `"subtype":"permission_denied"`) || !strings.Contains(loose, "Plan mode is on") {
		t.Error("a program that cut itself loose from the agent was asked, or not refused")
	}
}

// What a daemon that was killed knew of a conversation holds in the next.
func TestAKilledDaemonLoosensNothing(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	p := w.open(110, "--permission-mode", "manual", "--disallowed-tools", "Bash(touch *)")
	p.wait(ready)
	p.say("run: touch one")
	p.wait("The command is done.")
	p.waitStill()
	if err := syscall.Kill(w.daemonPID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	p.say("run: touch two")
	p.waitStill()
	p.say("run: mkdir three")
	p.wait("Do you want to proceed?")
	t.Log(p.screen())
	// Again with the question open: it is no yes.
	if err := syscall.Kill(w.daemonPID(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	t.Log(p.screen())
	p.keys("Escape")
	p.waitStill()
	if w.made("one") || w.made("two") || w.made("three") {
		t.Errorf("one %v, two %v, three %v", w.made("one"), w.made("two"), w.made("three"))
	}
}
