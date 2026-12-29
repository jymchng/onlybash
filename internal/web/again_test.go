package web

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// `onlybash web` is killed after a message was handed on and before the page
// had the answer. The page sends it again to the one started next, which
// remembers nothing: it is carried out once.
func TestSentOnceAcrossARestart(t *testing.T) {
	hold, runs := make(chan struct{}), make(chan struct{}, 20)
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
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	<-runs
	post := func(text, id string, again bool) (out sent) {
		t.Helper()
		st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", map[string]any{"text": text, "id": id, "again": again}, nil)
		if st != 202 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("%s: %d %s", text, st, body)
		}
		return out
	}
	restart := func() {
		l.web.sending.mu.Lock()
		l.web.sending.done = nil
		l.web.sending.order = nil
		l.web.sending.mu.Unlock()
	}
	first := post("slow please", "message-1", false)
	<-runs
	restart()
	if got := post("slow please", "message-1", true); got != first {
		t.Errorf("the turn that it started runs: %+v, want %+v", got, first)
	}
	second := post("and more", "message-2", false)
	restart()
	if got := post("and more", "message-2", true); got != second || !got.Queued {
		t.Errorf("it waits in the turn: %+v, want %+v", got, second)
	}
	close(hold)
	l.over(first.TaskID)
	for id, text := range map[string]string{"message-1": "slow please", "message-2": "and more"} {
		restart()
		if got := post(text, id, true); got.TaskID != first.TaskID {
			t.Errorf("%s after the end: %+v", id, got)
		}
	}
	// Nor does another turn that runs by now get it.
	hold = make(chan struct{})
	other := post("slow again", "message-4", false)
	restart()
	if got := post("and more", "message-2", true); got.TaskID != first.TaskID {
		t.Errorf("while another turn runs: %+v, want %s", got, first.TaskID)
	}
	close(hold)
	l.over(other.TaskID)
	// One that no turn has read is carried out.
	third := post("something else", "message-3", true)
	l.over(third.TaskID)
	var in struct{ Entries []entry }
	b.get("/v1/sessions/"+k.SessionID+"/transcript", &in)
	var said []string
	for _, e := range in.Entries {
		if e.Role == "user" {
			said = append(said, e.Content)
		}
	}
	if want := []string{"hello", "slow please", "and more", "slow again", "something else"}; !slices.Equal(said, want) {
		t.Errorf("said: %q, want %q", said, want)
	}
}

// The answer to a sign-in can be lost. Who asks with the same secret gets it
// again, for a minute; nobody else does.
func TestSignInAnswerLost(t *testing.T) {
	l := newLab(t, nil)
	code, err := l.devices.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	const secret = "0123456789abcdef0123456789abcdef"
	try := func(code, attempt string) (int, string, string) {
		resp := l.stranger().open("POST", "/web/sign-in", map[string]string{"code": code, "attempt": attempt}, nil)
		defer resp.Body.Close()
		var in struct{ Key string }
		_ = json.NewDecoder(resp.Body).Decode(&in)
		cookie := ""
		for _, c := range resp.Cookies() {
			cookie = c.Value
		}
		return resp.StatusCode, in.Key, cookie
	}
	if st, _, _ := try(code, "short"); st != 400 {
		t.Errorf("a short secret: %d", st)
	}
	st, key, cookie := try(code, secret)
	if st != 200 || key == "" || cookie == "" {
		t.Fatalf("%d", st)
	}
	if st, k, c := try(code, secret); st != 200 || k != key || c != cookie {
		t.Errorf("again: %d, another key %v", st, k != key)
	}
	for _, other := range []string{"", strings.Repeat("0", 32)} {
		if st, k, _ := try(code, other); st != 401 || k != "" {
			t.Errorf("with %q: %d", other, st)
		}
	}
	if list, _ := l.devices.List(); len(list) != 1 {
		t.Errorf("devices: %+v", list)
	}
	if _, err := l.devices.Revoke("all"); err != nil {
		t.Fatal(err)
	}
	if st, k, _ := try(code, secret); st != 401 || k != "" {
		t.Errorf("signed out since: %d", st)
	}
	code, _ = l.devices.NewCode()
	if st, _, _ := try(code, ""); st != 200 { // a page of an earlier version
		t.Errorf("without a secret: %d", st)
	}
	if st, _, _ := try(code, ""); st != 401 {
		t.Errorf("without a secret, again: %d", st)
	}
}

// The cookie and the key of a sign-in are in memory for a moment only.
func TestSignInIsForgotten(t *testing.T) {
	l := newLab(t, nil)
	code, err := l.devices.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	e := entered{life: 20 * time.Millisecond}
	if _, _, _, err := e.signIn(l.devices, code, "0123456789abcdef0123456789abcdef", "x"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		e.mu.Lock()
		n := len(e.list)
		e.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("it is still there")
		}
	}
}
