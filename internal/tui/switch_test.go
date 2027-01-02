package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

// switchLab is a terminal in the conversation ses_main, with flags that take
// something away. calls is what it asked the server to change; refuse makes
// the server fail where the path and body contain it.
type switchLab struct {
	t      *testing.T
	m      model
	dir    string // where ses_other works
	refuse string
	asked  []string // folders
	trust  bool
	done   int // trusts for one session that were taken back

	mu    sync.Mutex
	calls []string
}

func newSwitchLab(t *testing.T) *switchLab {
	t.Helper()
	l := &switchLab{t: t, dir: t.TempDir(), trust: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			call := r.Method + " " + r.URL.Path + " " + string(body)
			l.mu.Lock()
			l.calls = append(l.calls, call)
			l.mu.Unlock()
			if l.refuse != "" && strings.Contains(call, l.refuse) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.AgentID, o.SessionTitle = client.New(srv.URL), "agt_1", "MAIN-ONE"
	o.DisallowedTools, o.Permission = []string{"Bash(git push *)"}, core.PermPlan
	l.m = newModel(o)
	l.m.width, l.m.height, l.m.sessionID, l.m.used = 100, 40, "ses_main", true
	l.ways()
	return l
}

// ways gives the client what the command line gives it.
func (l *switchLab) ways() {
	l.m.opts.Opening = func(_ context.Context, _ *client.Client, id string, own *OwnFlags) (string, error) {
		if id == "ses_free" {
			return "", errors.New("that session runs without it")
		}
		return l.dir, nil
	}
	l.m.opts.AskToMove = func(dir string, _ io.Reader, _ io.Writer) (bool, func(), error) {
		l.asked = append(l.asked, dir)
		return l.trust, func() { l.done++ }, nil
	}
}

func (l *switchLab) changed() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.calls
	l.calls = nil
	return out
}

// does runs cmd to its end, all but the end of the client itself.
func (l *switchLab) does(cmd tea.Cmd) {
	l.t.Helper()
	for range 20 {
		if cmd == nil || l.m.moved != nil {
			return
		}
		msg := cmd()
		if msg == nil {
			return
		}
		next, more := l.m.Update(msg)
		l.m, cmd = next.(model), more
	}
	l.t.Fatal("it does not come to an end")
}

func (l *switchLab) key(k tea.KeyType) {
	l.t.Helper()
	next, cmd := l.m.Update(tea.KeyMsg{Type: k})
	l.m = next.(model)
	l.does(cmd)
}

func (l *switchLab) hub(rows ...hubSession) {
	l.t.Helper()
	l.m = update(l.t, l.m, agentHubLoadedMsg{sessions: rows})
}

// next is the client that the command line starts for what this one opened.
func (l *switchLab) next(from *Place) {
	l.t.Helper()
	e := l.m.moved
	if e == nil || !e.Open {
		l.t.Fatalf("nothing was opened: %+v", e)
	}
	l.m.keepUnsent(e.Visits)
	if e.Visits.Home == nil {
		e.Visits.Home = from
	}
	o := l.m.opts
	o.CameFrom, o.Attached, o.SessionTitle, o.NewSession, o.SessionID = e, e.To.Session != "", "", false, e.To.Session
	n := newModel(o)
	n.width, n.height = 100, 40
	l.m = n
	l.ways()
}

var (
	rowMain  = hubSession{SessionID: "ses_main", AgentID: "agt_1", TaskID: "tsk_main", Title: "MAIN-ONE", State: core.TaskCompleted}
	rowOther = hubSession{SessionID: "ses_other", AgentID: "agt_1", TaskID: "tsk_other", Title: "OTHER-TWO", State: core.TaskCompleted}
)

func current(h hubSession) hubSession { h.Current = true; return h }

// The conversation left goes into the background with its flags and its mode,
// in this order: that it is there comes last.
func TestOpeningASessionLeavesTheOtherInTheBackground(t *testing.T) {
	l := newSwitchLab(t)
	l.m.running = true // also in the middle of a turn
	l.hub(current(rowMain), rowOther)
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	e := l.m.moved
	if e == nil || !e.Open || e.To.Command != "attach" || e.To.Session != "ses_other" || e.Dir != l.dir || e.SessionID != "ses_main" {
		t.Fatalf("opened %+v", e)
	}
	if !slices.Equal(l.asked, []string{l.dir}) {
		t.Errorf("asked about %q", l.asked)
	}
	got := l.changed()
	want := []string{"POST /v1/sessions/ses_main/opened", "PATCH /v1/sessions/ses_main", "PATCH /v1/sessions/ses_main"}
	if len(got) != 3 {
		t.Fatalf("sent %q", got)
	}
	for i, in := range []string{"git push", `"plan"`, `"background":true`} {
		if !strings.HasPrefix(got[i], want[i]) || !strings.Contains(got[i], in) {
			t.Errorf("%d: sent %q", i, got[i])
		}
	}
	if e.Own == nil || !strings.Contains(e.Own.Flags["disallowed_tools"], "git push") {
		t.Errorf("the terminal's own flags do not go along: %+v", e.Own)
	}
}

// Whatever fails, one stays where one was, and it says why.
func TestNothingIsHalfOpened(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(*switchLab)
		says string
		sent int
		done int
	}{
		{"the flags are not stored", func(l *switchLab) { l.refuse = "/opened" }, "could not be put into the background", 1, 1},
		{"the mode is not stored", func(l *switchLab) { l.refuse = "plan" }, "could not be put into the background", 2, 1},
		{"it does not go to the background", func(l *switchLab) { l.refuse = "background" }, "could not be put into the background", 3, 1},
		{"no trust", func(l *switchLab) { l.trust = false }, "", 0, 0},
		{"the folder is gone", func(l *switchLab) { l.dir += "/gone" }, "is not there any more", 0, 0},
		{"a shell command runs", func(l *switchLab) { l.m.shellRunning = true }, "A ! command runs here", 0, 0},
		{"it is being summarised", func(l *switchLab) { l.m.compacting = true }, "being summarised", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newSwitchLab(t)
			c.do(l)
			l.hub(current(rowMain), rowOther)
			if c.name == "no trust" { // the question is another program's screen: here is its answer
				l.does(l.m.applyOpenAnswer(openAnswerMsg{to: &Place{Session: "ses_other", Dir: l.dir}}))
				c.says = "you did not trust"
			} else {
				l.key(tea.KeyDown)
				l.key(tea.KeyEnter)
			}
			if l.m.moved != nil || l.m.moving || l.m.sessionID != "ses_main" || l.m.overlay == nil {
				t.Errorf("moved %+v, moving %v", l.m.moved, l.m.moving)
			}
			if v := oneSpace(stripANSI(l.m.View())); !strings.Contains(v, "Not opened: ") || !strings.Contains(v, c.says) {
				t.Errorf("the hub does not say why:\n%s", v)
			}
			if got := l.changed(); len(got) != c.sent || l.done != c.done {
				t.Errorf("sent %q, took back %d trusts", got, l.done)
			}
		})
	}
	l := newSwitchLab(t)
	l.hub(current(rowMain), hubSession{SessionID: "ses_free", State: core.TaskCompleted})
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	if l.m.moved != nil || len(l.changed()) > 0 || len(l.asked) > 0 || !strings.Contains(l.m.overlay.failed, "runs without it") {
		t.Errorf("opened what these flags cannot hold for: %+v", l.m.overlay)
	}
}

func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// What is typed in a conversation is there again when one comes back, and is
// named before it is lost.
func TestWhatIsTypedStaysWithItsConversation(t *testing.T) {
	l := newSwitchLab(t)
	l.m.queued = []string{"/compact", "first look"}
	l.m.input.SetValue("half a thought")
	l.m.running = true
	l.hub(current(rowMain), rowOther)
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	l.next(&Place{Command: "attach", Session: "ses_main"})
	if l.m.sessionID != "ses_other" || l.m.input.Value() != "" || len(l.m.queued) > 0 {
		t.Fatalf("in %s: %q %q", l.m.sessionID, l.m.input.Value(), l.m.queued)
	}
	l.changed()
	l.m.input.SetValue("for the other")

	l.m.leave()
	if s := l.m.leaving; s == nil || !strings.Contains(strings.Join(s.stops, "\n"), "2 queued messages will not be sent · MAIN-ONE") {
		t.Errorf("leaving does not name them: %+v", s)
	}
	l.m.leaving = nil

	// Ctrl+Z opens the hub, and esc there goes back to the first one.
	l.key(tea.KeyCtrlZ)
	l.hub(current(rowOther), rowMain)
	l.key(tea.KeyEsc)
	if e := l.m.moved; e == nil || e.To.Session != "ses_main" {
		t.Fatalf("esc went to %+v", e)
	}
	if got := l.changed(); len(got) > 0 {
		t.Errorf("an open session is changed by leaving it: %q", got)
	}
	l.next(nil)
	if !slices.Equal(l.m.queued, []string{"/compact", "first look"}) || l.m.input.Value() != "half a thought" {
		t.Errorf("came back to %q and %q", l.m.queued, l.m.input.Value())
	}
	if w := l.m.waitsElsewhere(); len(w) > 0 {
		t.Errorf("still waits elsewhere: %q", w)
	}

	// At home esc only closes the hub.
	l.m.queued = nil
	l.hub(current(rowMain), rowOther)
	l.key(tea.KeyEsc)
	if l.m.moved != nil || l.m.overlay != nil {
		t.Errorf("esc at home: %+v", l.m.moved)
	}
	l.hub(current(rowMain), rowOther)
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	l.next(nil)
	if l.m.input.Value() != "for the other" {
		t.Errorf("the other draft is %q", l.m.input.Value())
	}
}

// What is entered while the other session is being looked up waits with the
// queue: a turn or a ! command begun now would lose its terminal at once.
func TestWhatIsEnteredWhileASessionOpensWaits(t *testing.T) {
	l := newSwitchLab(t)
	if l.m.openSession("ses_other") == nil || !l.m.moving {
		t.Fatal("it does not open")
	}
	for _, line := range []string{"!sleep 60", "and now", "/compact"} {
		l.m.input.SetValue(line)
		next, _ := l.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		l.m = next.(model)
	}
	if l.m.shellRunning || l.m.running || l.m.compacting || !slices.Equal(l.m.queued, []string{"!sleep 60", "and now", "/compact"}) {
		t.Errorf("a command runs: %v, a turn: %v, queued %q", l.m.shellRunning, l.m.running, l.m.queued)
	}
	l.m.interruptShell()
	l.changed()
}

// A conversation without a first message is in this terminal only: nothing is
// sent for it, and esc finds it again.
func TestAFreshConversationWaits(t *testing.T) {
	l := newSwitchLab(t)
	l.m.sessionID, l.m.used, l.m.opts.SessionTitle = "", false, "not begun"
	l.m.input.SetValue("my first words")
	l.hub(current(hubSession{}), rowOther)
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	if got := l.changed(); len(got) > 0 || l.m.moved == nil || !l.m.moved.Fresh {
		t.Fatalf("sent %q, %+v", got, l.m.moved)
	}
	l.next(&Place{Command: "root", Dir: l.dir, Args: []string{"--verbose=true"}})
	l.key(tea.KeyCtrlZ)
	l.hub(current(rowOther))
	l.key(tea.KeyEsc)
	if e := l.m.moved; e == nil || e.To.Command != "root" || !slices.Equal(e.To.Args, []string{"--verbose=true"}) {
		t.Fatalf("esc went to %+v", e)
	}
	l.next(nil)
	if l.m.input.Value() != "my first words" || l.m.opts.SessionTitle != "not begun" {
		t.Errorf("came back to %q, %q", l.m.input.Value(), l.m.opts.SessionTitle)
	}
}

// Esc in an open session that is idle leads nowhere, as in Claude Code.
func TestEscInAnOpenedSession(t *testing.T) {
	l := newSwitchLab(t)
	l.hub(current(rowMain), rowOther)
	l.key(tea.KeyDown)
	l.key(tea.KeyEnter)
	l.next(&Place{Command: "attach", Session: "ses_main"})
	l.key(tea.KeyEsc)
	if l.m.moved != nil || l.m.overlay != nil || l.m.sessionID != "ses_other" {
		t.Errorf("esc led away: %+v", l.m.moved)
	}
	if v := stripANSI(l.m.View()); strings.Contains(v, "› Session") || strings.Contains(v, "Message @") || strings.Contains(v, "◯ main") {
		t.Errorf("not an ordinary conversation:\n%s", v)
	}
}

// What of the terminal's flags only takes away holds for its own prompts, and
// the session is not told to keep them.
func TestNarrowedFlagsAreNotStored(t *testing.T) {
	l := newSwitchLab(t)
	l.m.opts.Keep = &Keeping{}
	l.m.opts.SetLimits(map[string]string{core.MetaNarrowed: "true", "disallowed_tools": "Bash(git push *)"})
	if l.m.tellOpened() != nil {
		t.Error("the session would keep them")
	}
	if meta := taskMetadata(&l.m.opts); meta[core.MetaNarrowed] != "true" {
		t.Errorf("a prompt does not say so: %v", meta)
	}
	kept := map[string]string{core.MetaNarrowed: "true"}
	from := &MovedError{Visits: &Visits{}, Own: &OwnFlags{Flags: map[string]string{"disallowed_tools": "Bash(git push *)", "allowed_tools": "Bash"}}}
	if n := VisitNote(kept, from, "ses_other"); !strings.Contains(n, "--disallowedTools") || strings.Contains(n, "--allowedTools") {
		t.Errorf("it says %q", n)
	}
	if n := VisitNote(kept, from, "ses_other"); n != "" {
		t.Errorf("twice: %q", n)
	}
	if n := VisitNote(map[string]string{}, from, "ses_third"); n != "" {
		t.Errorf("without a reason: %q", n)
	}
}

// A subagent has no name of its own to give: as in Claude Code the main
// conversation gets it, and the view says so.
func TestRenameWhileASubagentIsOnScreen(t *testing.T) {
	l := newSwitchLab(t)
	l.m.subagents = []subagentEntry{{TaskID: "tsk_sub", SessionID: "ses_sub", Name: "helper", State: core.TaskCompleted}}
	l.m.viewAgent(l.m.subagents[0])
	l.does(l.m.execCommandArgs("/rename", "NEW-NAME"))
	if got := l.changed(); len(got) != 1 || !strings.HasPrefix(got[0], "PATCH /v1/sessions/ses_main ") {
		t.Errorf("sent %q", got)
	}
	if v := stripANSI(l.m.View()); !strings.Contains(v, "Session renamed to: NEW-NAME") {
		t.Errorf("the view does not say so:\n%s", v)
	}
}

// What waits in the queue was typed in the conversation, also while one of its
// agents is on the screen when its turn comes.
func TestQueuedSkillWhileASubagentIsOnScreen(t *testing.T) {
	l := newSwitchLab(t)
	l.m.subagents = []subagentEntry{{TaskID: "tsk_sub", SessionID: "ses_sub", Name: "helper", State: core.TaskCompleted}}
	l.m.viewAgent(l.m.subagents[0])
	l.m.queued = []string{"/new-skill now"}
	msg, ok := l.m.dispatchQueued()().(commandLookedUpMsg)
	if !ok || !msg.main {
		t.Fatalf("%+v", msg)
	}
	msg.list = &client.SkillList{Skills: []skills.Skill{{Name: "new-skill", UserInvocable: true}}}
	l.m.applyLookedUp(msg)
	if !l.m.running || len(l.m.viewNotes) > 0 || l.m.viewedSessionID() != "ses_sub" {
		t.Errorf("running %v, said %q", l.m.running, l.m.viewNotes)
	}
}

// The check of an idle session has no turn: the line is there all the same, in
// every terminal that shows the session, and in no other.
func TestTheEndOfAnIdleGoalShows(t *testing.T) {
	for _, c := range []struct{ key, says string }{{"met", "✔ Goal achieved"}, {"limit", "◎ Goal ended by its own stop rule"}, {"impossible", "✘ Goal cannot be met"}} {
		l := newSwitchLab(t)
		l.m.opts.Attached = true
		l.m.mainRemote = &core.SessionGoal{Condition: "it is there", Driver: core.GoalKept, Tokens: 1200}
		goal := map[string]any{"goal": "it is there", "met": c.key != "impossible", "limit": c.key == "limit", "impossible": c.key == "impossible", "reason": "seen", "turns": 2.0, "elapsed_ms": 3000.0}
		l.m.handleNote(client.Notification{Type: "goal.checked", SessionID: "ses_other", Goal: goal})
		if h := strings.Join(l.m.history, ""); strings.Contains(h, "Goal") {
			t.Errorf("of another session: %q", h)
		}
		l.m.handleNote(client.Notification{Type: "goal.checked", SessionID: "ses_main", Goal: goal})
		if h := oneSpace(stripANSI(strings.Join(l.m.history, ""))); !strings.Contains(h, c.says) || !strings.Contains(h, "2 turns") || l.m.mainRemote != nil {
			t.Errorf("%s: %q, goal %+v", c.key, h, l.m.mainRemote)
		}
	}
}
