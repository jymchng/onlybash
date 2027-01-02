//go:build e2e && linux

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/runtime"
)

// Where the mode, the flags, the trust and the folder come from when a
// terminal opens another session, and what of the first one goes on
// (card #544).

// in runs onlybash in a folder, without a terminal.
func (w *walk) in(dir string, args ...string) (string, error) {
	w.t.Helper()
	cmd := exec.Command(w.exe, args...)
	if n := len(args) - 1; args[n] == "y" {
		cmd.Args, cmd.Stdin = cmd.Args[:n+1], strings.NewReader("y\n")
	}
	cmd.Env, cmd.Dir = w.env, dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// repository makes dir a git checkout that is trusted, until revoke.
func (w *walk) repository(dir string) (revoke func()) {
	w.t.Helper()
	w.write(filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	w.mkdir(filepath.Join(dir, ".git", "objects"))
	w.mkdir(filepath.Join(dir, ".git", "refs"))
	out, _ := w.in(dir, "trust", "y") // the answer
	hash := regexp.MustCompile(`sha256:[0-9a-f]+`).FindString(out)
	if out, err := w.in(dir, "trust", "--hash", hash); err != nil {
		w.t.Fatalf("trust: %v\n%s", err, out)
	}
	return func() {
		w.t.Helper()
		if out, err := w.in(dir, "trust", "--revoke"); err != nil {
			w.t.Fatalf("trust --revoke: %v\n%s", err, out)
		}
	}
}

// begun waits for the prompt and sends the first message.
func (p *terminal) begun(title string) (id string) {
	p.t.Helper()
	p.wait("❯")
	p.settled()
	p.say("words of " + title)
	p.wait("You said: words of " + title)
	id = p.session(title)["session_id"].(string)
	p.idle(id)
	p.settled()
	return id
}

// hubTo opens a row of the hub.
func (p *terminal) hubTo(title string) {
	p.t.Helper()
	p.settled()
	p.keys("Left")
	p.wait("describe a task for a new session")
	p.choose(title)
}

// sends sends a prompt in session id and returns its turn.
func (p *terminal) sends(id, text string) map[string]any {
	p.t.Helper()
	o := &visit{terminal: p, id: id}
	n := len(o.turns(id))
	p.say(text)
	turn := o.prompted(n)
	o.idle(id)
	p.settled()
	return turn
}

func mode(turn map[string]any) any {
	x, _ := turn["execution"].(map[string]any)
	return x["permission_mode"]
}

func TestOpenedSessionHasItsOwnModeFlagsAndFolder(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	b, c := filepath.Join(w.dir, "bee"), filepath.Join(w.dir, "sea")
	w.mkdir(b)
	revoke := w.repository(b)
	idB := w.inBackground(b, "BEE", "--dangerously-skip-permissions", "--disallowed-tools", "Bash(mkdir *)")
	revoke()
	idC := w.inBackground(c, "SEA", "--permission-mode", "manual", "--effort", "low")

	p := w.open(100, "-n", "MAIN", "--permission-mode", "plan", "--disallowed-tools", "Bash(touch *)", "--allowed-tools", "Bash(echo *)", "--effort", "high")
	main := p.begun("MAIN")

	// Another folder is asked about before anything of it is read. A no: one
	// stays, and the conversation is not put into the background.
	p.hubTo("BEE")
	p.wait("Do you trust this folder?", "bee")
	time.Sleep(time.Second) // a key typed before one reads it is no answer
	p.shot("switch-trust")
	p.keys("Enter") // No, stay in the folder I am in
	p.wait("Not opened: you did not trust")
	p.shot("switch-not-trusted")
	if w.ask("/v1/sessions/" + main)["background"] == true {
		t.Error("it was left all the same")
	}
	p.keys("Escape")
	p.waitGone("describe a task")
	p.hubTo("BEE")
	p.wait("Do you trust this folder?")
	time.Sleep(time.Second)
	p.keys("Down", "Enter")
	p.wait("You said: hello from BEE", "bypass permissions on", "goes by the flags this terminal was started with: --disallowedTools")
	p.waitGone("words of MAIN")
	p.shot("switch-opened")

	// Its mode and folder are its own; of the terminal's flags only what takes
	// something away holds.
	turn := p.sends(idB, "run: touch made")
	md := meta(turn)
	if mode(turn) != "bypassPermissions" || md["project_dir"] != b || md["allowed_tools"] != nil || md["effort"] != nil ||
		!strings.Contains(md["disallowed_tools"].(string), "Bash(touch *)") || !strings.Contains(md["disallowed_tools"].(string), "Bash(mkdir *)") {
		t.Errorf("sent in %v with %v", mode(turn), md)
	}
	if _, err := os.Stat(filepath.Join(b, "made")); err == nil {
		t.Error("a command ran that this terminal was started without")
	}
	// From elsewhere the session has its own flags only.
	n := len(w.turns(idB))
	if out, err := w.in(w.dir, "msg", idB, "from elsewhere"); err != nil {
		t.Fatalf("msg: %v\n%s", err, out)
	}
	if md := meta((&visit{terminal: p, id: idB}).prompted(n)); md["message_from"] == nil || md["disallowed_tools"] != "Bash(mkdir *)" {
		t.Errorf("the session keeps flags of the terminal that opened it: %v", md)
	}
	w.idle(idB)
	p.waitStill()

	// The next hop goes by them too, and has nothing of the one before.
	p.keys("C-z")
	p.wait("describe a task for a new session")
	p.choose("SEA")
	p.wait("You said: hello from SEA", "manual mode on")
	turn = p.sends(idC, "and here")
	md = meta(turn)
	if mode(turn) != "manual" || md["project_dir"] != c || md["effort"] != "low" || md["disallowed_tools"] != "Bash(touch *)" {
		t.Errorf("the second hop sends in %v with %v", mode(turn), md)
	}

	// Esc in the hub leads back to where the terminal began, and there all is
	// as it was.
	p.keys("C-z")
	p.wait("describe a task for a new session")
	p.keys("Escape")
	p.wait("You said: words of MAIN", "plan mode on")
	p.waitGone("describe a task")
	turn = p.sends(main, "back again")
	md = meta(turn)
	if mode(turn) != "plan" || md["project_dir"] != w.project || md["effort"] != "high" || md["disallowed_tools"] != "Bash(touch *)" || md["allowed_tools"] != "Bash(echo *)" || md["narrowed_here"] != nil {
		t.Errorf("back again it sends in %v with %v", mode(turn), md)
	}
	if s := w.ask("/v1/sessions/" + idB); s["permission_mode"] != "bypassPermissions" {
		t.Errorf("the mode of the opened session is now %v", s["permission_mode"])
	}
	if s := w.ask("/v1/sessions/" + idC); s["permission_mode"] != "manual" {
		t.Errorf("the mode of the second one is now %v", s["permission_mode"])
	}
}

// Nothing of the conversation that one leaves is lost, also in the middle of
// a turn or of a question, and none of it shows in the other.
func TestTheConversationLeftGoesOn(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.inBackground(filepath.Join(w.dir, "other"), "OTHER")
	p := w.open(100, "-n", "MAIN")
	main := p.begun("MAIN")
	p.say("slow 50")
	p.wait("word3")
	p.say("/export later.md ")
	p.typed("half a thought")
	// ← is for an empty prompt: the draft stays in the stash.
	p.keys("C-s")
	p.waitGone("half a thought")
	p.hubTo("OTHER")
	p.wait("You said: hello from OTHER")
	p.waitGone("word3")
	p.typed("for the other")
	p.keys("C-z")
	p.wait("describe a task for a new session")
	w.idle(main)
	p.keys("Escape")
	p.wait("word50", "draft stashed")
	p.shot("switch-back-again")
	p.keys("C-s")
	p.wait("half a thought")
	p.keys("C-u")

	// An open question is answered in its own conversation only.
	p.waitGone("half a thought")
	p.say("ask: Which colour?")
	p.wait("Which colour?", "Blue")
	time.Sleep(time.Second)
	p.keys("C-z")
	p.wait("describe a task for a new session", "Needs input")
	p.choose("OTHER")
	p.wait("You said: hello from OTHER", "for the other")
	time.Sleep(time.Second)
	if s := p.screen(); strings.Contains(s, "Which colour?") {
		p.fail("the question of the other conversation shows here", s)
	}
	p.shot("switch-question-elsewhere")
	p.keys("C-z")
	p.wait("describe a task for a new session")
	p.keys("Escape")
	p.wait("Which colour?", "Blue")
	time.Sleep(time.Second)
	p.keys("Down")
	p.settled()
	p.keys("Enter")
	p.wait("You chose blue.")
}

// When the session cannot be opened after all, one is back where one was.
func TestASessionThatDoesNotStart(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	dir := filepath.Join(w.dir, "broken")
	w.inBackground(dir, "BROKEN")
	p := w.open(100, "-n", "MAIN")
	main := p.begun("MAIN")
	w.write(filepath.Join(dir, ".onlybash", "settings.json"), `{"permissions":`)
	p.hubTo("BROKEN")
	p.until("neither opened nor said why", func(s string) bool {
		s = oneLine(s)
		return strings.Contains(s, "Not opened: ") && strings.Contains(s, "You said: words of MAIN") || strings.Contains(s, "You said: hello from BROKEN")
	})
	p.shot("switch-does-not-start")
	if strings.Contains(p.screen(), "Not opened: ") {
		if turn := p.sends(main, "still here"); meta(turn)["project_dir"] != w.project {
			t.Errorf("it goes on in %v", meta(turn)["project_dir"])
		}
	}
}

// A terminal that was started with less than the session has does not open it.
func TestARestrictedTerminalOpensNoFreeSession(t *testing.T) {
	t.Parallel()
	for _, flag := range []string{"--restricted", "--safe-mode", "--bare"} {
		t.Run(flag, func(t *testing.T) {
			t.Parallel()
			w := newWalk(t)
			w.inBackground(filepath.Join(w.dir, "other"), "FREE")
			w.inBackground(filepath.Join(w.dir, "third"), "ALIKE", flag)
			p := w.open(100, "-n", "MAIN", flag)
			p.begun("MAIN")
			p.hubTo("FREE")
			p.wait("Not opened: ", "started with "+flag, "onlybash attach")
			p.shot("switch-refused" + flag)
			p.keys("Escape")
			p.waitGone("describe a task")
			p.hubTo("ALIKE")
			p.wait("You said: hello from ALIKE")
		})
	}
}

// Nor one in a mode that its --settings forbid: for it the session would have to
// leave that mode, for everybody.
func TestAModeThatTheTerminalForbids(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.inBackground(w.project, "BYPASS", "--dangerously-skip-permissions")
	p := w.open(100, "-n", "MAIN", "--settings", `{"permissions":{"disableBypassPermissionsMode":"disable"}}`)
	p.begun("MAIN")
	p.hubTo("BYPASS")
	p.wait("Not opened: ", "bypassPermissions", "--settings of this terminal")
}

// Two terminals show one session: what one of them opens next leaves the
// other where it is, and both hear how its goal ends.
func TestTwoTerminalsInOneSession(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	id := w.inBackground(w.project, "SHARED")
	p := w.open(100, "-n", "MAIN")
	p.begun("MAIN")
	p.hubTo("SHARED")
	p.wait("You said: hello from SHARED")
	q := w.open(100, "attach", "SHARED")
	q.wait("You said: hello from SHARED")
	p.settled()
	p.sends(id, "from the first")
	p.keys("C-z")
	p.wait("describe a task for a new session")
	p.keys("Escape")
	p.wait("You said: words of MAIN")
	p.waitGone("describe a task")
	q.sends(id, "from the second")
	q.wait("You said: from the second")
	if w.ask("/v1/sessions/" + id)["background"] != true {
		t.Error("it is not in the background any more")
	}
}

// `onlybash attach` goes to the session's folder, and asks about it first.
func TestAttachGoesToTheFolder(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	dir := filepath.Join(w.dir, "other")
	w.mkdir(dir)
	revoke := w.repository(dir)
	id := w.inBackground(dir, "OTHER")
	revoke()

	// Without a terminal nobody is asked, and nothing waits for an answer.
	begin := time.Now()
	if out, code := w.started("", "attach", "OTHER"); time.Since(begin) > 20*time.Second || code != 0 || out != "Session "+id+" · OTHER\n" {
		t.Errorf("attach without a terminal: exit code %d, %q", code, out)
	}
	p := w.open(100, "attach", "OTHER")
	p.wait("Do you trust this folder?", "other")
	time.Sleep(time.Second)
	p.shot("attach-asks")
	p.keys("Escape")
	p.ended("1")
	p = w.open(100, "attach", "OTHER")
	p.wait("Do you trust this folder?", "other")
	time.Sleep(time.Second)
	p.keys("Down", "Enter")
	p.wait("You said: hello from OTHER")
	if turn := p.sends(id, "here"); meta(turn)["project_dir"] != dir {
		t.Errorf("it goes on in %v", meta(turn)["project_dir"])
	}
	p.keys("C-z")
	p.ended("0")

	// A folder that is gone is said, and the session opens all the same.
	if err := os.Rename(dir, dir+"-gone"); err != nil {
		t.Fatal(err)
	}
	p = w.open(100, "attach", "OTHER")
	p.wait("You said: here", "is not there any more")
}

// The daemon goes away while the hub is open: the session opens on the next
// one, and the conversation before is whole.
func TestTheDaemonGoesAwayBeforeASessionOpens(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	id := w.inBackground(filepath.Join(w.dir, "other"), "OTHER")
	p := w.open(100, "-n", "MAIN", "--disallowed-tools", "Bash(touch *)")
	main := p.begun("MAIN")
	p.settled()
	p.keys("Left")
	p.wait("describe a task for a new session", "OTHER")
	var lock struct{ PID int }
	data, err := os.ReadFile(filepath.Join(w.dir, "home", ".onlybash", "daemon.lock"))
	if err == nil {
		err = json.Unmarshal(data, &lock)
	}
	if err != nil || lock.PID == 0 {
		t.Fatal(err, lock.PID)
	}
	if err := syscall.Kill(lock.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.choose("OTHER")
	p.until("it is neither here nor there", func(s string) bool {
		return strings.Contains(s, "You said: hello from OTHER") || strings.Contains(oneLine(s), "Not opened: ")
	})
	p.shot("switch-daemon-gone")
	if !strings.Contains(p.screen(), "You said: hello from OTHER") {
		p.keys("Escape")
		p.waitGone("describe a task")
		p.hubTo("OTHER")
		p.wait("You said: hello from OTHER")
	}
	p.waitGone("describe a task")
	p.settled()
	if got := meta(p.sends(id, "here"))["disallowed_tools"]; got != "Bash(touch *)" {
		t.Errorf("sent without the flags of this terminal: %v", got)
	}
	p.keys("C-z")
	p.wait("describe a task for a new session")
	p.keys("Escape")
	p.wait("You said: words of MAIN")
	p.waitGone("describe a task")
	if md := meta(p.sends(main, "back")); md["disallowed_tools"] != "Bash(touch *)" || md["narrowed_here"] != nil {
		t.Errorf("back again it sends with %v", md)
	}
}

// What /plan says is on the screen of the opened session at every width, and
// the next prompt runs in plan mode there.
func TestPlanInAnOpenedSession(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	id := w.inBackground(filepath.Join(w.dir, "other"), "OTHER")
	for i, width := range []int{120, 76} {
		name := "MAIN-" + strings.Repeat("I", i+1)
		p := w.open(width, "-n", name)
		main := p.begun(name)
		p.hubTo("OTHER")
		p.wait("You said: hello from OTHER")
		p.waitGone("describe a task")
		p.settled()
		p.say("/plan ")
		if width == 120 { // room for the plan beside the conversation
			p.wait("Your next prompt gets a plan first")
		} else {
			p.wait("Turned on plan mode", "plan mode on")
		}
		p.shot("switch-plan-" + strconv.Itoa(width))
		if turn := p.sends(id, "what now"); mode(turn) != "plan" && meta(turn)[runtime.PlanAskedKey] == nil {
			t.Errorf("at %d columns the prompt runs in %v with %v", width, mode(turn), meta(turn))
		}
		if got := w.ask("/v1/sessions/" + main)["permission_mode"]; got == "plan" {
			t.Error("the conversation before is in plan mode too")
		}
	}
}

// What waits behind a turn or a ! command stays with its conversation, in its
// order, when another one is opened, and runs there (cards #538 and #544).
func TestAQueueStaysWithItsConversation(t *testing.T) {
	t.Parallel()
	type row struct {
		way   string
		width int
	}
	rows := []row{{"hub", 100}, {"tasks", 60}, {"attach", 60}}
	if os.Getenv("ONLYBASH_E2E_SHOTS") != "" {
		rows = append(rows, row{"hub", 60}, row{"tasks", 100}, row{"attach", 100})
	}
	for _, c := range rows {
		t.Run(c.way+strconv.Itoa(c.width), func(t *testing.T) {
			t.Parallel()
			w := newWalk(t)
			o := w.openOther(c.way)
			o.resize(c.width, "←")
			shot := func(name string) { o.shot("queue-" + c.way + strconv.Itoa(c.width) + "-" + name) }
			shell := func(command string) {
				t.Helper()
				o.keys("!")
				o.wait("! for shell mode")
				o.keys("-l", command)
				o.wait("! " + command)
				o.keys("Enter")
				o.waitGone("! for shell mode")
			}
			title := func(id string) string { return w.ask("/v1/sessions/" + id)["title"].(string) }
			to := func(id string) {
				t.Helper()
				time.Sleep(drawn) // not settled: that would wait for the end of a turn
				o.keys("Left")
				o.wait("describe a task for a new")
				o.choose(title(id))
			}
			// wrote: the ! command "pwd > FILE" ran there, and its turn in the session is over.
			wrote := func(id, dir, file string) {
				t.Helper()
				o.eventually(file+" in "+dir, func() (any, bool) {
					data, _ := os.ReadFile(filepath.Join(dir, file))
					return string(data), strings.TrimSpace(string(data)) == dir
				})
				o.eventually("no turn for "+file, func() (any, bool) {
					list := w.turns(id)
					return len(list), slices.ContainsFunc(list, func(k map[string]any) bool { return strings.Contains(k["input"].(string), "pwd > "+file) })
				})
				w.idle(id)
			}
			// The model reads what waited in a turn of its own, or in the one that
			// answers the ! command before it.
			read := func(text string) {
				t.Helper()
				o.until("the model did not read "+text, func(s string) bool {
					s = oneLine(s)
					return strings.Contains(s, "You said: "+text) || strings.Contains(s, "while you were working: "+text)
				})
			}
			main := w.kept(o.main)

			// A ! command that runs: one stays, and what waits behind it goes on.
			shell("sleep 8; echo it is over")
			o.say("typed meanwhile")
			shell("pwd > first")
			to(o.main)
			o.wait("Not opened: A ! command runs here.")
			shot("1-command-runs")
			o.choose(title(o.id))
			o.waitGone("describe a task for a new")
			wrote(o.id, o.folder, "first")
			read("typed meanwhile")
			w.idle(o.id)
			if now := w.kept(o.main); !reflect.DeepEqual(now, main) {
				t.Errorf("the other conversation is %v, and was %v", now, main)
			}

			// A turn at work, with a queue.
			n := len(w.turns(o.id))
			o.say("slow 70")
			o.wait("word3")
			shell("pwd > second")
			o.say("/rename NEW-NAME ")
			o.say("last words")
			shot("2-queue")
			to(o.main)
			o.wait("You said: words of")
			o.waitGone("last words")
			shot("3-the-other-one")
			shell("pwd > mine")
			wrote(o.main, o.dir, "mine")
			w.idle(o.id)
			if _, err := os.Stat(filepath.Join(o.folder, "second")); err == nil || len(w.turns(o.id)) != n+1 {
				t.Errorf("the queue ran without its terminal: %v, %d turns after %d", err, len(w.turns(o.id)), n)
			}
			main = w.kept(o.main)
			to(o.id)
			wrote(o.id, o.folder, "second")
			read("last words")
			w.idle(o.id)
			o.settled()
			shot("4-back")
			field("title", "NEW-NAME")(o, nil)
			if now := w.kept(o.main); !reflect.DeepEqual(now, main) {
				t.Errorf("the other conversation is %v, and was %v", now, main)
			}
		})
	}
}
