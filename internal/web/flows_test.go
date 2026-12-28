package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// runs asks for one command, then says that it is over.
func runs(command string) script {
	return func(_ context.Context, req model.Request) model.Message {
		if req.Messages[len(req.Messages)-1].Role == model.RoleTool {
			return say("over")
		}
		return bash(command)
	}
}

func (b *browser) answer(a approval, label string, confirmed bool) (int, string) {
	b.l.t.Helper()
	return b.do("POST", "/v1/approvals/"+a.ID+"/answer", map[string]any{"answers": map[string]string{a.Questions[0].Question: label}, "confirmed": confirmed}, nil)
}

// The browser shows the terminal's text and choices, but for those that last,
// and it asks twice.
func TestPermissionFromTheBrowser(t *testing.T) {
	l := newLab(t, runs("touch made"))
	b := l.browser()
	k := l.turn("make it", core.PermManual, nil)
	a := b.question()
	raw, err := l.api.ListApprovals(context.Background(), k.ID, core.ApprovalPending)
	if err != nil || len(raw) != 1 {
		t.Fatalf("%v, %v", raw, err)
	}
	q := raw[0].Questions[0]
	if a.Questions[0].Question != q.Question || !a.Questions[0].InTerminal {
		t.Errorf("the question: %+v, the terminal's: %+v", a.Questions[0], q)
	}
	shown := map[string]bool{}
	for _, o := range a.Questions[0].Options {
		shown[o.Label] = true
	}
	withheld := 0
	for _, o := range q.Options {
		if shown[o.Label] != (o.Scope != "") {
			t.Errorf("%q (scope %q) shown: %v", o.Label, o.Scope, shown[o.Label])
		}
		if o.Scope == "" {
			withheld++
			if st, body := b.answer(a, o.Label, true); st != 403 || errCode(body) != "not_from_browser" {
				t.Errorf("%q: %d %s", o.Label, st, body)
			}
		}
	}
	if withheld == 0 {
		t.Error("no lasting choice was asked about: the test proves nothing")
	}
	yes := a.Questions[0].Options[0]
	if yes.Confirm == "" {
		t.Errorf("not asked twice: %+v", yes)
	}
	if st, body := b.answer(a, yes.Label, false); st != 409 || errCode(body) != "confirm_required" {
		t.Errorf("unconfirmed: %d %s", st, body)
	}
	if exists(filepath.Join(l.dir, "made")) {
		t.Fatal("it ran before anybody allowed it")
	}
	if st, body := b.answer(a, yes.Label, true); st != 200 {
		t.Fatalf("allowed: %d %s", st, body)
	}
	if l.over(k.ID); !exists(filepath.Join(l.dir, "made")) {
		t.Error("it did not run")
	}
}

func TestDenyFromTheBrowser(t *testing.T) {
	l := newLab(t, runs("touch made"))
	b := l.browser()
	k := l.turn("make it", core.PermManual, nil)
	a := b.question()
	decide := func(d string) (int, string) {
		return b.do("POST", "/v1/approvals/"+a.ID+"/decision", map[string]string{"decision": d}, nil)
	}
	for _, d := range []string{"approved", "expired", ""} {
		if st, body := decide(d); st != 403 {
			t.Errorf("%q: %d %s", d, st, body)
		}
	}
	if st, body := decide("denied"); st != 200 {
		t.Fatalf("denied: %d %s", st, body)
	}
	if st, _ := decide("denied"); st != 409 {
		t.Errorf("again: %d", st)
	}
	l.until("the end", func() bool {
		_, _ = b.do("POST", "/v1/tasks/"+k.ID+"/cancel", struct{}{}, nil)
		got, err := l.api.GetTask(context.Background(), k.ID)
		return err == nil && got.State.Terminal()
	})
	if exists(filepath.Join(l.dir, "made")) {
		t.Error("it ran")
	}
}

// Two browsers and a terminal answer at the same time: one of them is taken.
func TestOneAnswerCounts(t *testing.T) {
	l := newLab(t, runs("echo x >> made"))
	one, two := l.browser(), l.browser()
	k := l.turn("make it", core.PermManual, nil)
	a := one.question()
	yes := a.Questions[0].Options[0]
	var wg sync.WaitGroup
	var mu sync.Mutex
	taken := 0
	try := func(fn func() bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if fn() {
				mu.Lock()
				taken++
				mu.Unlock()
			}
		}()
	}
	for range 5 {
		for _, b := range []*browser{one, two} {
			try(func() bool {
				st, body := b.answer(a, yes.Label, true)
				if st != 200 && st != 409 {
					t.Errorf("%d %s", st, body)
				}
				return st == 200
			})
		}
		try(func() bool {
			err := l.api.AnswerFrom(context.Background(), a.ID, "", map[string]string{a.Questions[0].Question: yes.Label}, "")
			if err != nil && !client.IsConflict(err) {
				t.Error(err)
			}
			return err == nil
		})
	}
	wg.Wait()
	if taken != 1 {
		t.Errorf("%d answers were taken", taken)
	}
	l.over(k.ID)
	if b, _ := os.ReadFile(filepath.Join(l.dir, "made")); strings.TrimSpace(string(b)) != "x" {
		t.Errorf("it ran so often: %q", b)
	}
}

// What the runtime did not mark, what is of no known kind, and text that hides
// something never become a choice.
func TestChoices(t *testing.T) {
	q := core.Question{Question: "Run?\x1b[8m rm -rf ~", Kind: core.QuestionPermission, Options: []core.QuestionOption{
		{Label: "Yes", Scope: core.ScopeOnce}, {Label: "Yes, always"}, {Label: "No", Scope: core.ScopeNo}}}
	v := viewQuestion(&q)
	if strings.ContainsRune(v.Question, 0x1b) || !strings.Contains(v.Question, "rm -rf ~") {
		t.Errorf("%q", v.Question)
	}
	if len(v.Options) != 2 || !v.InTerminal || v.Options[0].Confirm == "" || v.Options[1].Confirm != "" || !v.Closed {
		t.Errorf("%+v", v)
	}
	for _, given := range []string{"Yes, always", " yes,  ALWAYS ", "", "of course", "Yes, No"} {
		if _, _, err := pick(&q, given); err == nil {
			t.Errorf("%q was taken", given)
		}
	}
	plan := core.Question{Question: "Go?", Kind: core.QuestionPlan, Options: []core.QuestionOption{{Label: "Yes, and accept edits"}, {Label: "Yes, ask me", Scope: core.ScopeOnce}}}
	if a, asks, err := pick(&plan, "make it shorter"); err != nil || a != "make it shorter" || asks != "" {
		t.Errorf("words about a plan: %q %q %v", a, asks, err)
	}
	if _, _, err := pick(&plan, "yes, and accept  edits"); err == nil {
		t.Error("a left-out choice was taken as words")
	}
	odd := core.Question{Question: "?", Kind: "new", Options: []core.QuestionOption{{Label: "Yes", Scope: core.ScopeOnce}}}
	if v := viewQuestion(&odd); len(v.Options) != 0 || !v.InTerminal || !v.Closed {
		t.Errorf("a kind that nobody knows: %+v", v)
	}
	if _, _, err := pick(&odd, "Yes"); err == nil {
		t.Error("a kind that nobody knows was answered")
	}
	own := core.Question{Question: "Which?", MultiSelect: true, Options: []core.QuestionOption{{Label: "a, b"}, {Label: "c"}}}
	if a, _, err := pick(&own, "a, b, c"); err != nil || a != "a, b, c" {
		t.Errorf("%q %v", a, err)
	}
	if a := viewApproval(&core.Approval{Kind: "", Detail: "x"}); !a.InTerminal {
		t.Error("an approval of the old kind can be given")
	}
	ev := viewEvent(&core.Event{Type: "question.asked", Data: map[string]any{"approval_id": "a", "questions": []core.Question{q}, "more": "x"}})
	if b, _ := json.Marshal(ev); strings.Contains(string(b), "always") || strings.Contains(string(b), "more") {
		t.Errorf("the event: %s", b)
	}
}

func TestSend(t *testing.T) {
	hold, runs := make(chan struct{}), make(chan struct{}, 10)
	l := newLab(t, func(ctx context.Context, req model.Request) model.Message {
		runs <- struct{}{}
		if strings.Contains(req.Messages[len(req.Messages)-1].Content, "slow") {
			select {
			case <-hold:
			case <-ctx.Done():
			}
		}
		return say("fine")
	})
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, map[string]string{"append_system_prompt": "short words"}).ID)
	path := "/web/sessions/" + k.SessionID + "/send"
	post := func(text, id string) (st int, out sent) {
		st, body := b.do("POST", path, map[string]string{"text": text, "id": id}, nil)
		_ = json.Unmarshal([]byte(body), &out)
		return st, out
	}
	st, first := post("slow please", "message-1")
	if st != 202 || first.TaskID == "" || first.Queued {
		t.Fatalf("%d %+v", st, first)
	}
	if st, again := post("slow please", "message-1"); st != 202 || again != first {
		t.Errorf("sent twice: %d %+v", st, again)
	}
	<-runs // of "hello"
	<-runs
	st, second := post("and more", "message-2")
	if st != 202 {
		t.Errorf("while it runs: %d %+v", st, second)
	}
	if _, again := post("and more", "message-2"); again != second {
		t.Errorf("sent twice: %+v, %+v", second, again)
	}
	close(hold)
	got := l.over(first.TaskID)
	if got.Execution.PermissionMode != core.PermManual || got.Metadata["append_system_prompt"] != "short words" || got.Metadata["project_dir"] != l.dir || got.Metadata[core.MetaBrowser] == "" {
		t.Errorf("the turn: %+v %v", got.Execution, got.Metadata)
	}
	l.over(second.TaskID)
	n := 0
	l.until("both messages", func() bool {
		var in struct{ Entries []entry }
		b.get("/v1/sessions/"+k.SessionID+"/transcript", &in)
		n = 0
		for _, e := range in.Entries {
			if e.Role == "user" && e.Content == "and more" {
				n++
			}
		}
		return n > 0
	})
	if n != 1 {
		t.Errorf("the message is there %d times", n)
	}
	// The page finds its message by the id that it gave.
	if _, stream := b.do("GET", "/v1/tasks/"+second.TaskID+"/events/stream", nil, nil); second.Queued && !strings.Contains(stream, `"message-2"`) {
		t.Errorf("no event names the message: %s", stream)
	}
	if !second.Queued {
		t.Error("the running turn did not take the message")
	}
	for text, want := range map[string]int{"  \n": 400, strings.Repeat("ä", maxMessage+1): 413} {
		if st, _ := post(text, "message-3"); st != want {
			t.Errorf("%.5q: %d", text, st)
		}
	}
}

func TestNoMessagesWithoutPermissionChecks(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermBypass, nil).ID)
	st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", map[string]string{"text": "go on", "id": "message-1"}, nil)
	if st != 403 || errCode(body) != "not_from_browser" {
		t.Errorf("%d %s", st, body)
	}
	var s session
	if b.get("/v1/sessions/"+k.SessionID, &s); s.CannotSend == "" {
		t.Errorf("%+v", s)
	}
}

func TestStreamGoesOn(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	path := "/v1/tasks/" + k.ID + "/events/stream"
	seqs := func(edit func(*http.Request)) (out []string) {
		resp := b.open("GET", path, nil, edit)
		defer resp.Body.Close()
		for f := range read(resp.Body) {
			out = append(out, f.id)
		}
		return out
	}
	all := seqs(nil)
	if len(all) < 4 {
		t.Fatalf("events: %v", all)
	}
	rest := seqs(func(r *http.Request) { r.Header.Set("Last-Event-ID", all[1]) })
	if fmt.Sprint(rest) != fmt.Sprint(all[2:]) {
		t.Errorf("after %s: %v, want %v", all[1], rest, all[2:])
	}
	if st, _ := b.do("GET", path+"?after_seq=x", nil, nil); st != 400 {
		t.Errorf("after_seq=x: %d", st)
	}
}

func TestRevokedDeviceHearsNothing(t *testing.T) {
	old := watchEvery
	watchEvery = 20 * time.Millisecond
	t.Cleanup(func() { watchEvery = old })
	l := newLab(t, nil)
	b, other := l.browser(), l.browser()
	resp := b.open("GET", "/v1/events/stream", nil, nil)
	defer resp.Body.Close()
	stays := other.open("GET", "/v1/events/stream", nil, nil)
	defer stays.Body.Close()
	got := read(resp.Body)
	list, err := l.devices.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	if n, err := OpenDevices(filepath.Dir(filepath.Dir(l.devices.path))).Revoke(list[0].ID); err != nil || n != 1 { // another process
		t.Fatalf("%d %v", n, err)
	}
	end := time.After(10 * time.Second)
	for open := true; open; {
		select {
		case _, open = <-got:
		case <-end:
			t.Fatal("the stream is still open")
		}
	}
	if st, _ := b.do("GET", "/v1/sessions", nil, nil); st != 401 {
		t.Errorf("revoked: %d", st)
	}
	k := l.turn("hello", core.PermManual, nil)
	for f := range read(stays.Body) {
		if strings.Contains(f.data, k.ID) {
			return
		}
	}
	t.Error("the other device hears nothing either")
}

// A page that reads nothing is told to read again; it holds nobody up.
func TestSlowPage(t *testing.T) {
	var n news
	ch := n.add()
	for i := range 1000 {
		n.tell(client.Notification{Type: "task.changed", TaskID: fmt.Sprint(i)})
	}
	last := client.Notification{}
	lost := false
	for len(ch) > 0 {
		last = <-ch
		lost = lost || last.Type == reload
	}
	if !lost || last.TaskID != "999" {
		t.Errorf("lost %v, last %+v", lost, last)
	}
}

// 50 open pages, each with its two streams, cost little, and the daemon has
// one stream of changes for all of them. The test's own clients are counted
// too.
func TestFiftyPages(t *testing.T) {
	hold := make(chan struct{})
	l := newLab(t, func(ctx context.Context, _ model.Request) model.Message {
		select {
		case <-hold:
		case <-ctx.Done():
		}
		return say("fine")
	})
	defer close(hold)
	var devices []*browser
	for range 5 {
		devices = append(devices, l.browser())
	}
	k := l.turn("hello", core.PermManual, nil)
	used := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc + m.StackInuse
	}
	before := used()
	for i := range 50 {
		for _, path := range []string{"/v1/events/stream", "/v1/tasks/" + k.ID + "/events/stream"} {
			resp := devices[i%5].open("GET", path, nil, nil)
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("page %d: %d", i, resp.StatusCode)
			}
		}
	}
	l.until("the streams", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		n := 0
		for _, r := range l.seen {
			if strings.HasSuffix(r, k.ID+"/events/stream") {
				n++
			}
		}
		return n == 50
	})
	cost := int64(used()) - int64(before)
	t.Logf("50 pages: %d KB, clients included", cost>>10)
	if cost > 20<<20 {
		t.Errorf("50 pages cost %d MB", cost>>20)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, r := range l.seen {
		if r == "GET /v1/events/stream" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the daemon has %d streams of changes", n)
	}
}
