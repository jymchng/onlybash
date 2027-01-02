//go:build e2e && linux

package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// A session that is opened from the agents hub, from /tasks or with
// `onlybash attach` is the conversation of the terminal from then on
// (card #544): what is done there is read back from the daemon here, for that
// session and for the one the terminal had before.

// ask reads JSON from the walk's daemon, as the person's own terminal does.
func (w *walk) ask(path string) map[string]any {
	w.t.Helper()
	home := filepath.Join(w.dir, "home", ".onlybash")
	var lock struct{ URL string }
	data, err := os.ReadFile(filepath.Join(home, "daemon.lock"))
	if err == nil {
		err = json.Unmarshal(data, &lock)
	}
	key, kerr := os.ReadFile(filepath.Join(home, "daemon", "control.key"))
	if err != nil || kerr != nil {
		w.t.Fatal(err, kerr)
	}
	req, _ := http.NewRequest(http.MethodGet, lock.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		w.t.Fatal(path, err)
	}
	return out
}

func rows(in map[string]any, key string) (out []map[string]any) {
	list, _ := in[key].([]any)
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

// session is a session by its name, nil when there is none.
func (w *walk) session(title string) map[string]any {
	w.t.Helper()
	for _, s := range rows(w.ask("/v1/sessions?limit=200"), "sessions") {
		if s["title"] == title {
			return w.ask("/v1/sessions/" + s["session_id"].(string))
		}
	}
	return nil
}

// turns are the prompts of a session, the oldest first.
func (w *walk) turns(id string) []map[string]any {
	w.t.Helper()
	list := rows(w.ask("/v1/tasks?limit=200&order=desc&session_id="+id), "tasks")
	slices.Reverse(list)
	return list
}

func meta(turn map[string]any) map[string]any {
	m, _ := turn["metadata"].(map[string]any)
	return m
}

// kept is all that a command could change of a session.
func (w *walk) kept(id string) map[string]any {
	w.t.Helper()
	s := w.ask("/v1/sessions/" + id)
	out := map[string]any{"turns": len(w.turns(id)), "transcript": len(rows(w.ask("/v1/sessions/"+id+"/transcript"), "entries"))}
	for _, k := range []string{"title", "workspace", "permission_mode", "model", "provider", "goal", "background", "color", "status", "opened"} {
		out[k] = s[k]
	}
	return out
}

// eventually waits until right is, with what was last seen for a failure.
func (p *terminal) eventually(what string, right func() (any, bool)) {
	p.t.Helper()
	for end := time.Now().Add(waitLimit); ; time.Sleep(pollEvery) {
		got, ok := right()
		if ok {
			return
		}
		if time.Now().After(end) {
			data, _ := json.Marshal(got)
			p.fail(what+": "+string(data), p.screen())
		}
	}
}

// inBackground starts a session in the background, in folder dir.
func (w *walk) inBackground(dir, name string, args ...string) string {
	w.t.Helper()
	w.mkdir(dir)
	cmd := exec.Command(w.exe, append(append([]string{"--bg", "-n", name}, args...), "hello from "+name)...)
	cmd.Env, cmd.Dir = w.env, dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("--bg: %v\n%s", err, out)
	}
	id := w.session(name)["session_id"].(string)
	w.idle(id)
	return id
}

func (w *walk) idle(id string) {
	w.t.Helper()
	for end := time.Now().Add(waitLimit); ; time.Sleep(pollEvery) {
		turns := w.turns(id)
		if len(turns) > 0 && !slices.ContainsFunc(turns, func(k map[string]any) bool {
			return !slices.Contains([]any{"COMPLETED", "FAILED", "CANCELLED"}, k["state"])
		}) {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("%s is still at work", id)
		}
	}
}

// choose opens the row of the hub or of /tasks that has text in it.
func (p *terminal) choose(text string) {
	p.t.Helper()
	p.wait(text)
	p.until("no row with "+text+" can be chosen", func(screen string) bool {
		row := ""
		for line := range strings.Lines(screen) {
			if strings.Contains(line, text) {
				row = line // the last: above it is the conversation
			}
		}
		if strings.Contains(row, "❯") {
			return true
		}
		key := "Down"
		if at := strings.Index(screen, "\n❯ "); strings.Contains(screen, "describe a task") && strings.Index(screen, row) < at {
			key = "Up" // the hub begins at the conversation one comes from
		}
		p.keys(key)
		time.Sleep(drawn)
		return false
	})
	p.keys("Enter")
}

// visit is a terminal that began in MAIN and then opened another session.
type visit struct {
	*terminal
	way         string
	main, id    string // the sessions
	dir, folder string // where MAIN and the other work
}

// openOther begins a conversation and opens another one from it.
func (w *walk) openOther(way string) *visit {
	w.t.Helper()
	n := strings.Repeat("I", w.panes+1)
	o := &visit{way: way, dir: w.project, folder: filepath.Join(w.dir, "other")}
	main, other := "MAIN-"+n, "OTHER-"+n
	if way != "tasks" {
		o.id = w.inBackground(o.folder, other)
	}
	p := w.open(100, "-n", main)
	o.terminal = p
	p.wait(ready[:len("←")])
	p.say("words of " + main)
	p.wait("You said: words of " + main)
	o.main = w.session(main)["session_id"].(string)
	w.idle(o.main)
	switch way {
	case "hub":
		p.settled()
		p.keys("Left")
		p.choose(other)
	case "tasks": // a copy, in the same folder
		o.folder = w.project
		p.say("/fork words of " + other)
		p.eventually("no copy", func() (any, bool) {
			for _, s := range rows(w.ask("/v1/sessions?limit=200"), "sessions") {
				if s["copy_of"] == o.main {
					o.id = s["session_id"].(string)
				}
			}
			return nil, o.id != ""
		})
		w.idle(o.id)
		p.settled()
		p.say("/tasks ")
		p.wait("❯ Earlier in this session (1)")
		p.keys("Enter") // shows them
		p.choose(w.ask("/v1/sessions/" + o.id)["title"].(string))
	case "attach":
		p.keys("C-c", "C-c")
		p.ended("0")
		p = w.open(100, "attach", o.id)
		o.terminal = p
	}
	said := "You said: hello from " + other
	if way == "tasks" {
		said = "You said: words of " + other
	}
	p.wait(said, "←")
	p.waitGone("describe a task")
	p.settled()
	if s := p.screen(); strings.Contains(s, "› Session") || strings.Contains(s, "Message @") || strings.Contains(s, main) && way != "tasks" {
		p.fail("it is not an ordinary conversation", s)
	}
	return o
}

// prompted is the newest prompt of the session, once there are more than n.
func (o *visit) prompted(n int) (turn map[string]any) {
	o.t.Helper()
	o.eventually("no new turn in "+o.id, func() (any, bool) {
		list := o.turns(o.id)
		if len(list) > n {
			turn = list[len(list)-1]
		}
		return len(list), turn != nil
	})
	return turn
}

// asks sends a prompt and returns what the daemon has of it.
func (o *visit) asks(text string) map[string]any {
	o.t.Helper()
	n := len(o.turns(o.id))
	o.say(text)
	turn := o.prompted(n)
	o.wait("You said: " + text)
	o.idle(o.id)
	o.settled()
	return turn
}

// A command that acts on the conversation, and how the daemon shows it.
type acting struct {
	args string
	// done is called once the command was typed.
	done func(o *visit, before map[string]any)
	// leaves: the terminal goes elsewhere with it, so it has one of its own.
	leaves bool
}

func field(key string, want any) func(*visit, map[string]any) {
	return func(o *visit, _ map[string]any) {
		o.t.Helper()
		o.eventually("its "+key, func() (any, bool) { got := o.ask("/v1/sessions/" + o.id)[key]; return got, got == want })
	}
}

// turned: a turn starts in the session.
func turned(o *visit, before map[string]any) {
	o.t.Helper()
	o.prompted(before["turns"].(int))
	o.idle(o.id)
}

func flagged(key, want string) func(*visit, map[string]any) {
	return func(o *visit, _ map[string]any) {
		o.t.Helper()
		if got, _ := meta(o.asks("and now"))[key].(string); !strings.Contains(got, want) {
			o.fail("the next prompt has "+key+" "+got, o.screen())
		}
	}
}

// ended: the program ends, and the session stays in the background or not.
func endedWith(background bool) func(*visit, map[string]any) {
	return func(o *visit, _ map[string]any) {
		o.t.Helper()
		o.ended("0")
		if got := o.ask("/v1/sessions/" + o.id)["background"] == true; got != background {
			o.fail("in the background: "+map[bool]string{true: "yes", false: "no"}[got], o.screen())
		}
	}
}

var actsOnOpened = map[string]acting{
	"/rename":     {args: "better", done: field("title", "better")},
	"/plan":       {done: field("permission_mode", "plan")},
	"/effort":     {args: "high", done: flagged("effort", "high")},
	"/add-dir":    {args: "{extra}", done: flagged("add_dirs", "extra")},
	"/init":       {done: turned},
	"/debug":      {args: "it hangs", done: turned},
	"/statusline": {args: "show the folder", done: turned},
	"/subtask": {args: "look around", done: func(o *visit, _ map[string]any) {
		o.eventually("no subagent", func() (any, bool) {
			list := rows(o.ask("/v1/tasks?limit=50&order=desc"), "tasks")
			return len(list), slices.ContainsFunc(list, func(k map[string]any) bool {
				return strings.Contains(k["input"].(string), "look around") && k["parent_task_id"] != nil && slices.ContainsFunc(o.turns(o.id), func(up map[string]any) bool { return up["task_id"] == k["parent_task_id"] })
			})
		})
	}},
	"/goal": {args: "the sun shines", done: func(o *visit, _ map[string]any) {
		o.eventually("no goal", func() (any, bool) {
			g, _ := o.ask("/v1/sessions/" + o.id)["goal"].(map[string]any)
			return g, g != nil && g["condition"] == "the sun shines" && g["driver"] == "server"
		})
		o.say("/goal clear")
		field("goal", nil)(o, nil)
		o.keys("Escape")
		o.idle(o.id)
	}},
	"/compact": {done: func(o *visit, before map[string]any) {
		o.eventually("it was not summarised", func() (any, bool) { now := o.kept(o.id)["transcript"]; return now, now != before["transcript"] })
	}},
	"/permissions": {args: "deny Bash(rm *)", done: func(o *visit, _ map[string]any) {
		rule := func(dir string) bool {
			data, _ := os.ReadFile(filepath.Join(dir, ".onlybash", "settings.local.json"))
			return strings.Contains(string(data), "Bash(rm *)")
		}
		o.eventually("no rule in "+o.folder, func() (any, bool) { return nil, rule(o.folder) })
		if o.folder != o.dir && rule(o.dir) {
			o.fail("the rule is in the folder of the other conversation", o.screen())
		}
		o.wait("Bash(rm *)")
	}},
	"/export": {args: "out.md", done: func(o *visit, _ map[string]any) {
		o.eventually("no file", func() (any, bool) {
			data, _ := os.ReadFile(filepath.Join(o.folder, "out.md"))
			return string(data), strings.Contains(string(data), "OTHER-")
		})
	}},
	"/fork": {args: "on its own", done: func(o *visit, _ map[string]any) {
		o.eventually("no copy of it", func() (any, bool) {
			return nil, slices.ContainsFunc(rows(o.ask("/v1/sessions?limit=200"), "sessions"), func(s map[string]any) bool { return s["copy_of"] == o.id })
		})
	}},
	"/status": {done: func(o *visit, _ map[string]any) {
		o.wait(o.id, "background job · attached")
		o.keys("Escape")
	}},
	"/background": {leaves: true, done: endedWith(true)},
	"/exit":       {leaves: true, done: endedWith(true)},
	"/quit":       {leaves: true, done: endedWith(true)},
	"/stop": {leaves: true, done: func(o *visit, before map[string]any) {
		field("background", nil)(o, before)
		if o.way != "attach" {
			o.wait("describe a task for a new session")
			return
		}
		o.ended("0")
	}},
	"/branch": {args: "my branch", leaves: true, done: func(o *visit, _ map[string]any) {
		o.eventually("no branch", func() (any, bool) { s := o.session("my branch"); return s, s != nil && s["copy_of"] == o.id })
	}},
	"/clear": {leaves: true, done: func(o *visit, before map[string]any) {
		o.waitGone("hello from")
		o.say("a new one")
		o.wait("You said: a new one")
		list := rows(o.ask("/v1/tasks?limit=1&order=desc"), "tasks")
		if list[0]["session_id"] == o.id || list[0]["session_id"] == o.main || meta(list[0])["project_dir"] != o.folder {
			o.fail("the new conversation is not in its folder", o.screen())
		}
		if now := o.kept(o.id); now["transcript"] != before["transcript"] {
			o.fail("the cleared one is changed", o.screen())
		}
	}},
	"/cd": {args: "{extra}", leaves: true, done: func(o *visit, _ map[string]any) {
		o.wait("Now in")
		flagged("project_dir", "extra")(o, nil)
	}},
	"/restart": {leaves: true, done: func(o *visit, _ map[string]any) {
		o.wait("Started again")
		o.asks("still here")
	}},
}

// notOfOne are the commands that are not about a conversation, or change
// nothing of one without an answer on the screen: they are opened, and both
// sessions must be as before. Why one is not even opened is in its text.
var notOfOne = map[string]string{
	"/help": "", "/usage": "", "/stats": "", "/config": "", "/autocompact": "", "/hooks": "", "/mcp": "", "/memory": "", "/plugin": "", "/skills": "", "/skill-doctor": "",
	"/search": "", "/context": "", "/rate-limit-options": "", "/workflows": "", "/tasks": "", "/list-agents": "", "/reload-plugins": "", "/reload-skills": "", "/doctor": "", "/import": "",
	"/schedule": "", "/notifications": "", "/color": "", "/changelog": "", "/keybindings": "", "/terminal-setup": "", "/focus": "", "/theme": "", "/scroll-speed": "", "/output-style": "",
	"/rewind": "", "/resume": "", "/diff": "", "/sandbox": "", "/copy": "", "/model": "", "/goal-max": "", "/btw": "", "/recap": "",
	"/login": "signs in at the website", "/logout": "signs out there", "/restart-daemon": "ends the daemon under the test",
}

func TestEverySlashCommandInAnOpenedSession(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"hub", "tasks", "attach"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			w := newWalk(t)
			w.closedOff()
			extra := filepath.Join(w.dir, "extra")
			w.mkdir(extra)
			runs := func(o *visit, name string, c acting) {
				t.Helper()
				main, before := o.kept(o.main), o.kept(o.id)
				o.say(strings.TrimRight(name+" "+strings.ReplaceAll(c.args, "{extra}", extra), " ") + " ")
				c.done(o, before)
				if now := o.kept(o.main); !reflect.DeepEqual(now, main) {
					o.fail(name+" changed the conversation the terminal had before", o.screen())
				}
				o.shot("opened-" + way + strings.ReplaceAll(name, "/", "-"))
			}
			o := w.openOther(way)
			commands := o.slashCommands()
			for _, name := range commands {
				_, acts := actsOnOpened[name]
				if _, other := notOfOne[name]; acts == other {
					t.Errorf("%s belongs in actsOnOpened, with what it does to the session, or in notOfOne", name)
				}
			}
			for name := range notOfOne {
				if !slices.Contains(commands, name) {
					t.Errorf("notOfOne has %q, which is no command", name)
				}
			}
			main, before := o.kept(o.main), o.kept(o.id)
			for _, name := range commands {
				if why, ok := notOfOne[name]; ok && why == "" {
					o.opensSlash(name)
				}
			}
			if now := o.kept(o.main); !reflect.DeepEqual(now, main) {
				t.Errorf("the conversation before is %v, and was %v", now, main)
			}
			if now := o.kept(o.id); !reflect.DeepEqual(now, before) {
				t.Errorf("the session is %v, and was %v", now, before)
			}
			for _, name := range commands {
				if c := actsOnOpened[name]; c.done != nil && !c.leaves {
					runs(o, name, c)
					o.settled()
				}
			}
			for _, name := range commands {
				if c := actsOnOpened[name]; c.leaves {
					runs(w.openOther(way), name, c)
				}
			}
		})
	}
}
