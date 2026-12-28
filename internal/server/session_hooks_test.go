package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// turn runs a prompt of a session as a client would; session "" makes one.
func (h *hookHarness) turn(session, input string, meta map[string]string) *core.Task {
	h.t.Helper()
	id := h.submit(session, input, meta)
	return waitTask(h.t, h.srv, id)
}

func (h *hookHarness) submit(session, input string, meta map[string]string) string {
	h.t.Helper()
	h.n++
	md := map[string]string{ProjectDirKey: h.project}
	for k, v := range meta {
		md[k] = v
	}
	task := &core.Task{ID: fmt.Sprintf("tsk_turn%d", h.n), AgentID: "agt_spawner", SessionID: session, State: core.TaskAccepted, Input: input,
		Execution: core.DefaultExecutionConfig(), Metadata: md, CreatedAt: core.Now(), Version: 1}
	if err := h.srv.Store.CreateTask(context.Background(), task); err != nil {
		h.t.Fatal(err)
	}
	if err := h.srv.executor.Run(context.Background(), task.ID); err != nil {
		h.t.Fatal(err)
	}
	return task.ID
}

// post is a client's request about a session; it returns the status and body.
func (h *hookHarness) post(session, path, body string) (int, string) {
	h.t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/sessions/"+session+"/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (h *hookHarness) end(session, reason string) string {
	h.t.Helper()
	code, body := h.post(session, "hooks", `{"event":"SessionEnd","kind":"`+reason+`"}`)
	if code != http.StatusOK {
		h.t.Fatalf("SessionEnd: %d %s", code, body)
	}
	return body
}

// between does everything that can run a hook outside a run.
func (h *hookHarness) between(session string) {
	h.t.Helper()
	h.end(session, "other")
	if code, body := h.post(session, "hooks", `{"event":"Notification","kind":"idle_prompt","message":"m"}`); code != http.StatusOK {
		h.t.Fatalf("Notification: %d %s", code, body)
	}
	h.post(session, "compact", `{}`)
}

// logging is settings whose hooks for events write "event kind" lines to
// h.mark and print out.
func (h *hookHarness) logging(out string, events ...string) {
	var groups []string
	for _, ev := range events {
		cmd, _ := json.Marshal(fmt.Sprintf(`grep -oE '"(source|reason|trigger|notification_type)":"[a-z_]+"' | sed 's/^/%s /' >> %s; %s`, ev, h.mark, out))
		groups = append(groups, fmt.Sprintf(`"%s":[{"hooks":[{"type":"command","command":%s}]}]`, ev, cmd))
	}
	h.write(h.shared(), `{"hooks":{`+strings.Join(groups, ",")+`}}`)
	h.approve()
}

func (h *hookHarness) logged() string {
	data, _ := os.ReadFile(h.mark)
	return regexp.MustCompile(`"[a-z_]+":"([a-z_]+)"`).ReplaceAllString(strings.TrimSpace(string(data)), "$1")
}

func texts(n int) (out []model.FakeTurn) {
	for range n {
		out = append(out, model.FakeTurn{Text: "ok"})
	}
	return out
}

// lastPrompt is the newest user message of the last request to the model.
func (h *hookHarness) lastPrompt() string {
	reqs := h.fake.Requests()
	msgs := reqs[len(reqs)-1].Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == model.RoleUser {
			return msgs[i].Content
		}
	}
	return ""
}

// What SessionStart prints reaches the model with the first prompt, once for
// each start.
func TestSessionStartContextReachesTheModel(t *testing.T) {
	h := newHookHarness(t, texts(6))
	h.logging("echo on call: Ann", hooks.SessionStart)
	const ctxText = "Output of a SessionStart hook the user configured:\non call: Ann"
	first := h.turn("", "one", nil)
	if p := h.lastPrompt(); !strings.HasPrefix(p, "one") || !strings.Contains(p, ctxText) {
		t.Fatalf("first prompt %q", p)
	}
	for _, c := range []struct {
		start string
		again bool
	}{{"", false}, {"resume", true}, {"clear", true}, {"fork", true}, {"nonsense", false}} {
		meta := map[string]string{}
		if c.start != "" {
			meta[SessionStartKey] = c.start
		}
		h.turn(first.SessionID, "two", meta)
		if got := strings.Contains(h.lastPrompt(), ctxText); got != c.again {
			t.Errorf("start %q: context %v", c.start, got)
		}
	}
	if got, want := h.logged(), "SessionStart startup\nSessionStart resume\nSessionStart clear\nSessionStart fork"; got != want {
		t.Errorf("ran\n%s", got)
	}
}

func TestSessionStartNamesTheSessionAndFailsOpen(t *testing.T) {
	h := newHookHarness(t, texts(2))
	h.write(h.shared(), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo '{\"hookSpecificOutput\":{\"hookEventName\":\"SessionStart\",\"sessionTitle\":\"Payments\"}}'"},
		{"type":"command","command":"echo no vpn >&2; exit 1"},{"type":"command","command":"sleep 20","timeout":0.2}]}]}}`)
	h.approve()
	task := h.turn("", "one", nil)
	if task.State != core.TaskCompleted {
		t.Fatalf("%s %s", task.State, task.Error)
	}
	sess, err := h.srv.Store.GetSession(context.Background(), task.SessionID)
	if err != nil || sess.Title != "Payments" || len(parentEvents(t, h.srv, task.ID, "session.titled")) != 1 {
		t.Fatalf("title %q %v", sess.Title, err)
	}
	said := ""
	for _, ev := range parentEvents(t, h.srv, task.ID, "hook.finished") {
		m, _ := ev.Data["message"].(string)
		said += m + "\n"
	}
	if !strings.Contains(said, "failed (exit code 1): no vpn") || !strings.Contains(said, "its time limit") {
		t.Errorf("said %q", said)
	}
}

// SessionEnd runs once for each time a session is used.
func TestSessionEndNeverTwice(t *testing.T) {
	h := newHookHarness(t, texts(3))
	h.logging("echo cannot save >&2; exit 1", hooks.SessionEnd)
	id := h.turn("", "one", nil).SessionID
	if body := h.end(id, "prompt_input_exit"); !strings.Contains(body, "SessionEnd hook: failed (exit code 1): cannot save") {
		t.Errorf("said %s", body)
	}
	h.end(id, "other")
	h.turn(id, "two", map[string]string{SessionStartKey: "resume"})
	h.end(id, "clear")
	if got := h.logged(); got != "SessionEnd prompt_input_exit\nSessionEnd clear" {
		t.Errorf("ran\n%s", got)
	}
	for _, bad := range []string{`{"event":"PreToolUse","kind":"other"}`, `{"event":"SessionEnd","kind":"x"}`, `{"event":"SessionEnd"}`} {
		if code, _ := h.post(id, "hooks", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := h.post("ses_none", "hooks", `{"event":"SessionEnd","kind":"other"}`); code != http.StatusNotFound {
		t.Errorf("no such session: %d", code)
	}
}

// A terminal closed while a turn works: the hooks come after the turn.
func TestSessionEndWaitsForTheTurn(t *testing.T) {
	files := filepath.Join(t.TempDir(), "files")
	h := newHookHarness(t, bashTurns("while [ ! -e go ]; do sleep 0.05; done; touch turn-over"))
	h.logging("ls > "+files, hooks.SessionEnd)
	now := core.Now()
	if err := h.srv.Store.CreateSession(context.Background(), &core.Session{ID: "ses_long", AgentID: "agt_spawner",
		Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	id := h.submit("ses_long", "one", nil)
	if body := h.end("ses_long", "other"); !strings.Contains(body, `"later":true`) || fileExists(files) {
		t.Fatalf("said %s", body)
	}
	h.write(filepath.Join(h.project, "go"), "")
	waitTask(t, h.srv, id)
	var got string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && got == ""; time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(files)
		got = string(data)
	}
	if !strings.Contains(got, "turn-over") {
		t.Errorf("ran before the turn was over; it saw %q", got)
	}
	h.end("ses_long", "other")
	if got := h.logged(); got != "SessionEnd other" {
		t.Errorf("ran\n%s", got)
	}
}

func TestSessionEndHangIsCut(t *testing.T) {
	t.Setenv("ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS", "200")
	h := newHookHarness(t, texts(1))
	h.logging("sleep 20", hooks.SessionEnd)
	id := h.turn("", "one", nil).SessionID
	began := time.Now()
	if body := h.end(id, "other"); !strings.Contains(body, "stopped after 200ms") {
		t.Errorf("said %s", body)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("took %s", d)
	}
}

// onceStore calls then once, after a look at the tasks while an end is due.
type onceStore struct {
	store.Store
	due  func() bool
	then func()
	did  atomic.Bool
}

func (s *onceStore) ListTasks(ctx context.Context, f store.TaskFilter) ([]*core.Task, error) {
	tasks, err := s.Store.ListTasks(ctx, f)
	if s.due() && !s.did.Swap(true) {
		s.then()
	}
	return tasks, err
}

// The last turn is over at the moment its session is ended and takes the
// hooks: who ends it, and who ends it again meanwhile, waits for them and hears
// what they said (card #419).
func TestSessionEndTakenByTheTurn(t *testing.T) {
	h := newHookHarness(t, texts(1))
	h.logging("touch began; while [ ! -e go ]; do sleep 0.02; done; echo cannot save >&2; exit 1", hooks.SessionEnd)
	e, id := h.srv.executor, ""
	h.srv.Store = &onceStore{Store: h.srv.Store, due: func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.endDue) > 0
	}, then: func() { // between the look for a busy turn and the hooks
		go e.turnOver(context.Background(), id)
		for deadline := time.Now().Add(10 * time.Second); !fileExists(filepath.Join(h.project, "began")); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Error("the turn did not take the hooks")
				return
			}
		}
	}}
	id = h.turn("", "one", nil).SessionID
	said := make(chan string, 2)
	go func() { said <- h.end(id, "other") }()
	for !fileExists(filepath.Join(h.project, "began")) && !t.Failed() {
		time.Sleep(5 * time.Millisecond)
	}
	go func() { said <- h.end(id, "clear") }()
	select {
	case body := <-said:
		t.Errorf("answered while the hooks run: %s", body)
		said <- body
	case <-time.After(200 * time.Millisecond):
	}
	h.write(filepath.Join(h.project, "go"), "")
	for range 2 {
		if body := <-said; !strings.Contains(body, "cannot save") {
			t.Errorf("said %s", body)
		}
	}
	if got := h.logged(); got != "SessionEnd other" {
		t.Errorf("ran\n%s", got)
	}
}

func TestNoPersistenceEndsBeforeItIsForgotten(t *testing.T) {
	h := newHookHarness(t, texts(1))
	h.logging("true", hooks.SessionEnd)
	task := h.turn("", "one", map[string]string{"no_session_persistence": "true"})
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := h.srv.Store.GetSession(context.Background(), task.SessionID); err != nil {
			break
		}
	}
	if got := h.logged(); got != "SessionEnd other" {
		t.Errorf("ran %q", got)
	}
}

func TestCompactHooks(t *testing.T) {
	long := strings.Repeat("do it ", 400)
	summary := model.FakeTurn{Text: "<summary>so far</summary>"}
	t.Run("instructions and context", func(t *testing.T) {
		h := newHookHarness(t, []model.FakeTurn{{Text: "ok"}, summary, {Text: "ok"}})
		h.logging("echo keep the ids", hooks.PreCompact, hooks.SessionStart)
		id := h.turn("", long, nil).SessionID
		if code, body := h.post(id, "compact", `{"instructions":"be brief"}`); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		if p := h.lastPrompt(); !strings.Contains(p, "be brief") || !strings.Contains(p, "from a PreCompact hook the user configured:\nkeep the ids") {
			t.Errorf("summary asked with %q", p[max(0, len(p)-400):])
		}
		h.turn(id, "next", nil)
		reqs := h.fake.Requests()
		if got := reqs[len(reqs)-1].Messages[0].Content; !strings.Contains(got, "so far") || !strings.Contains(got, "Output of a SessionStart hook") {
			t.Errorf("after: %q", got)
		}
		if got := h.logged(); got != "SessionStart startup\nPreCompact manual\nSessionStart compact" {
			t.Errorf("ran\n%s", got)
		}
	})
	t.Run("blocked", func(t *testing.T) {
		h := newHookHarness(t, []model.FakeTurn{{Text: "ok"}, summary})
		h.logging("echo not in a release >&2; exit 2", hooks.PreCompact)
		id := h.turn("", long, nil).SessionID
		calls := h.fake.Calls()
		code, body := h.post(id, "compact", `{}`)
		if code != http.StatusConflict || !strings.Contains(body, "a PreCompact hook stopped the compaction: not in a release") || h.fake.Calls() != calls {
			t.Errorf("%d %s", code, body)
		}
	})
}

func TestNotificationHook(t *testing.T) {
	h := newHookHarness(t, texts(1))
	h.logging("exit 2", hooks.Notification)
	id := h.turn("", "one", nil).SessionID
	for _, kind := range []string{"permission_prompt", "idle_prompt"} {
		if code, body := h.post(id, "hooks", `{"event":"Notification","kind":"`+kind+`","message":"m"}`); code != http.StatusOK || strings.TrimSpace(body) != "{}" {
			t.Fatalf("%d %s", code, body)
		}
	}
	if got := h.logged(); got != "Notification permission_prompt\nNotification idle_prompt" {
		t.Errorf("ran\n%s", got)
	}
}

// The project's folder and what applies there come from the session's own
// turn: neither --bare nor a changed file is a way around the approval.
func TestSessionHooksKeepTheRunsRules(t *testing.T) {
	h := newHookHarness(t, texts(3))
	h.logging("true", hooks.SessionStart, hooks.SessionEnd, hooks.Notification, hooks.PreCompact)
	h.between(h.turn("", strings.Repeat("do it ", 400), map[string]string{"bare": "true"}).SessionID)
	h.between(h.turn("", strings.Repeat("do it ", 400), map[string]string{"setting_sources": config.SourceUser}).SessionID)
	id := h.turn("", "one", nil).SessionID
	if got := h.logged(); got != "SessionStart startup" {
		t.Fatalf("ran\n%s", got)
	}
	data, _ := os.ReadFile(h.shared())
	h.write(h.shared(), strings.Replace(string(data), "true", "true;true", 1))
	h.between(id)
	if got := h.logged(); got != "SessionStart startup" {
		t.Errorf("after an edit nobody approved, ran\n%s", got)
	}
}

// Card #404: an async hook of a turn ends with the conversation.
func TestAsyncHookEndsWithTheSession(t *testing.T) {
	h := newHookHarness(t, texts(2))
	dir := t.TempDir()
	h.write(h.shared(), `{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","async":true,"command":"echo $$ > '`+dir+`/pid'; sleep 30; echo > '`+dir+`/done'"}]}]}}`)
	h.approve()
	id := h.turn("", "one", nil).SessionID
	gone := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err != nil }
	for deadline := time.Now().Add(10 * time.Second); gone("pid"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not start")
		}
	}
	h.end(id, "other")
	ended := make(chan struct{})
	go func() { h.srv.executor.asyncHooks.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("it goes on")
	}
	if !gone("done") {
		t.Error("it ran to its end")
	}
}

// Card P34: a background check that ends with exit code 2 starts a turn of an
// idle conversation, which reads what the check printed.
func TestAsyncRewakeStartsATurn(t *testing.T) {
	h := newHookHarness(t, texts(3))
	h.write(h.shared(), `{"hooks":{"Stop":[{"hooks":[{"type":"command","asyncRewake":true,"command":"[ -e '`+h.mark+`' ] && exit 0; touch '`+h.mark+`'; sleep 0.3; echo 'two tests fail' >&2; exit 2"}]}]}}`)
	h.approve()
	first := h.turn("", "one", interactive)
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if reqs := h.fake.Requests(); len(reqs) > 1 {
			if last := fmt.Sprint(reqs[len(reqs)-1].Messages); !strings.Contains(last, "two tests fail") {
				t.Errorf("the model read %s", last)
			}
			ev := parentEvents(t, h.srv, first.ID, "session.notice_delivered")
			if len(ev) != 1 || ev[0].Data["kind"] != "hook" || ev[0].Data["name"] != "Stop" || ev[0].Data["summary"] != "two tests fail" {
				t.Errorf("the person sees %+v", ev)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no turn started")
		}
	}
}

// What a SessionStart hook writes to CLAUDE_ENV_FILE is there for the commands
// of this turn and of the later ones, and goes with the conversation.
func TestSessionStartSetsVariables(t *testing.T) {
	h := newHookHarness(t, repeatTurns(2, `echo "kind=$KIND"`))
	h.write(h.shared(), `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"echo 'export KIND=dev' >> \"$CLAUDE_ENV_FILE\""}]}]}}`)
	h.approve()
	session := ""
	for _, start := range []string{"", "resume"} {
		task := h.turn(session, "go", map[string]string{SessionStartKey: start})
		session = task.SessionID
		reqs := h.fake.Requests()
		msgs := reqs[len(reqs)-1].Messages
		if last := msgs[len(msgs)-1]; last.Role != model.RoleTool || !strings.Contains(last.Content, "kind=dev") {
			t.Errorf("start %q, %s: %+v", start, task.State, last)
		}
	}
	root, _ := h.srv.DataDir()
	files, _ := filepath.Glob(filepath.Join(root, "sessions", session, "env", "*.sh"))
	if len(files) != 1 {
		t.Errorf("the conversation keeps %v", files)
	}
}

// After /cd the hooks of the new folder hear of it with the next prompt, once,
// and what the old folder's hooks set is gone.
func TestCwdChanged(t *testing.T) {
	h := newHookHarness(t, repeatTurns(4, `echo "from=$FROM"`))
	other := filepath.Join(t.TempDir(), "other")
	set := `{"hooks":{"CwdChanged":[{"hooks":[{"type":"command","command":"cat > ` + h.mark + `; echo \"export FROM=$(basename \"$PWD\")\" >> \"$CLAUDE_ENV_FILE\""}]}]}}`
	h.write(filepath.Join(config.Home(), "settings.json"), set)
	for _, src := range hooks.Load(h.project, nil).Sources {
		if src.Scope == config.ScopeUser && src.Status != hooks.StatusApproved {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.write(filepath.Join(other, "README"), "x")
	session := ""
	for i, c := range []struct {
		dir, want string
		runs      bool
	}{{h.project, "from=\\n", false}, {other, "from=other\\n", true}, {other, "from=other\\n", false}, {h.project, "from=" + filepath.Base(h.project) + "\\n", true}} {
		_ = os.Remove(h.mark)
		task := h.turn(session, "go", map[string]string{ProjectDirKey: c.dir})
		session = task.SessionID
		reqs := h.fake.Requests()
		msgs := reqs[len(reqs)-1].Messages
		if last := msgs[len(msgs)-1]; !strings.Contains(last.Content, c.want) {
			t.Errorf("turn %d, %s: %s", i, task.State, last.Content)
		}
		said, _ := os.ReadFile(h.mark)
		if ran := len(said) > 0; ran != c.runs || ran && !strings.Contains(string(said), `"new_cwd":"`+c.dir+`"`) {
			t.Errorf("turn %d: the hook got %s", i, said)
		}
	}
}

// A SessionStart hook's initialUserMessage begins a print-mode run; the
// person's prompt follows once it is answered.
func TestSessionStartBeginsAPrintRun(t *testing.T) {
	say := func(s string) model.FakeTurn { return model.FakeTurn{Text: s} }
	h := newHookHarness(t, []model.FakeTurn{say("one"), say("two"), say("alone"), say("typed")})
	h.write(h.shared(), `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"echo '{\"hookSpecificOutput\":{\"hookEventName\":\"SessionStart\",\"initialUserMessage\":\"look around first\"}}'"}]}]}}`)
	h.approve()
	users := func() []string {
		reqs := h.fake.Requests()
		var out []string
		for _, m := range reqs[len(reqs)-1].Messages {
			if m.Role == model.RoleUser {
				out = append(out, m.Content)
			}
		}
		return out
	}
	is := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("the model got %q", got)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("message %d: %q", i, got[i])
			}
		}
	}
	task := h.turn("", "fix the bug", map[string]string{SessionStartKey: "startup", "await_background_agents": "true"})
	if task.State != core.TaskCompleted || task.Result != "two" {
		t.Errorf("%s: %q", task.State, task.Result)
	}
	is(users(), "look around first", "fix the bug")
	h.turn("", "placeholder", map[string]string{SessionStartKey: "startup", "await_background_agents": "true", noPromptKey: "true"})
	is(users(), "look around first")
	// Not in a conversation that a person has open.
	h.turn("", "fix the bug", map[string]string{SessionStartKey: "startup"})
	is(users(), "fix the bug")
	// Nothing to begin with: said, and no model is asked.
	n := len(h.fake.Requests())
	h.write(h.shared(), `{}`)
	if task := h.turn("", "placeholder", map[string]string{SessionStartKey: "startup", "await_background_agents": "true", noPromptKey: "true"}); task.State != core.TaskFailed || len(h.fake.Requests()) != n {
		t.Errorf("without a message: %s, %d requests", task.State, len(h.fake.Requests())-n)
	}
}

// reloadSkills has a skill that the hook installs work in the first prompt.
func TestSessionStartReloadsSkills(t *testing.T) {
	for _, again := range []string{"true", "false"} {
		h := newHookHarness(t, repeatTurns(1, "true"))
		h.write(filepath.Join(h.project, "install.sh"), `mkdir -p .onlybash/skills/greet
printf -- '---\nname: greet\ndescription: says hello\n---\nSay hello to everybody.\n' > .onlybash/skills/greet/SKILL.md
echo '{"hookSpecificOutput":{"hookEventName":"SessionStart","reloadSkills":`+again+`}}'
`)
		h.write(h.shared(), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"sh ./install.sh"}]}]}}`)
		h.approve()
		h.turn("", "/greet", map[string]string{SessionStartKey: "startup"})
		reqs := h.fake.Requests()
		msgs := reqs[0].Messages
		if got := strings.Contains(msgs[len(msgs)-1].Content, "Say hello to everybody."); got != (again == "true") {
			t.Errorf("reloadSkills %s: %q", again, msgs[len(msgs)-1].Content)
		}
	}
}

// Card #464: nobody is told that a Notification hook failed, so the daemon's
// log has to say why, such as a webhook that is refused.
func TestHookFailure(t *testing.T) {
	t.Parallel()
	for want, d := range map[string]map[string]any{
		"the server answered 403 Forbidden":     {"outcome": "error", "error": "the server answered 403 Forbidden"},
		"failed (exit code 3): no such channel": {"outcome": "error", "exit_code": 3, "message": "failed (exit code 3): no such channel"},
		"error, exit code 3":                    {"outcome": "error", "exit_code": 3},
		"timeout":                               {"outcome": "timeout"},
	} {
		if got := hookFailure(d); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
