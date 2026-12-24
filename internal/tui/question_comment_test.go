package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

var kTab = tea.KeyMsg{Type: tea.KeyTab}

// commentPrompt is a permission prompt that takes keys; sent holds what the
// daemon got. With old set, the daemon knows no comments.
func commentPrompt(t *testing.T, m model, old bool) (model, *[]map[string]any) {
	t.Helper()
	sent := &[]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/answer") {
			var in map[string]any
			_ = json.Unmarshal(raw, &in)
			*sent = append(*sent, in)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	m.width, m.height = 100, 40
	m.opts.Client = client.New(srv.URL)
	m.running, m.taskID = true, "tsk_1"
	pq := q("touch b.txt\n\nDo you want to proceed?", "Bash command", false, "Yes", "Yes, and don't ask again", "No, and tell OnlyBash")
	pq["kind"] = core.QuestionPermission
	if !old {
		for _, i := range []int{0, 2} {
			pq["options"].([]any)[i].(map[string]any)["comment"] = true
		}
	}
	m.openQuestions(questionEvent(pq))
	m.settleQuestion()
	m.question.pauseEnds = time.Time{}
	return m, sent
}

func commentRunes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// answerWith presses the keys and runs what the last one starts.
func answerWith(t *testing.T, m model, keys ...tea.KeyMsg) model {
	t.Helper()
	m = pressKeys(t, m, keys[:len(keys)-1]...)
	if m.question == nil {
		t.Fatal("answered too early")
	}
	m.question.pauseEnds = time.Time{}
	if cmd := m.handleQuestionKey(keys[len(keys)-1]); cmd != nil {
		cmd()
	}
	return m
}

func TestCommentGoesWithTheAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		keys            []tea.KeyMsg
		answer, comment string
	}{
		"yes":              {[]tea.KeyMsg{kTab, commentRunes("run"), kSpace, commentRunes("3 times"), kEnter}, "Yes", "run 3 times"},
		"digits are text":  {[]tea.KeyMsg{kTab, commentRunes("1"), commentRunes("2"), kEnter}, "Yes", "12"},
		"no":               {[]tea.KeyMsg{kDown, kDown, kTab, commentRunes("use c.txt"), kEnter}, "No, and tell OnlyBash", "use c.txt"},
		"empty":            {[]tea.KeyMsg{kTab, kSpace, kEnter}, "Yes", ""},
		"closed":           {[]tea.KeyMsg{kTab, commentRunes("later"), kTab, kEnter}, "Yes", ""},
		"opened again":     {[]tea.KeyMsg{kTab, commentRunes("later"), kTab, kTab, kEnter}, "Yes", "later"},
		"esc":              {[]tea.KeyMsg{kTab, commentRunes("later"), kEsc}, "No, and tell OnlyBash", ""},
		"arrows stay":      {[]tea.KeyMsg{kTab, kDown, commentRunes("here"), kEnter}, "Yes", "here"},
		"not on the rule":  {[]tea.KeyMsg{kDown, kTab, commentRunes("x"), kEnter}, "Yes, and don't ask again", ""},
		"shift+tab closes": {[]tea.KeyMsg{kTab, commentRunes("a"), {Type: tea.KeyShiftTab}, kEnter}, "Yes", ""},
		"pasted lines":     {[]tea.KeyMsg{kTab, {Type: tea.KeyRunes, Runes: []rune("a\nb"), Paste: true}, kEnter}, "Yes", "a b"},
	} {
		m, sent := commentPrompt(t, newModel(plainOpts()), false)
		mode := m.opts.Permission
		m = answerWith(t, m, tc.keys...)
		if m.question != nil || len(*sent) != 1 {
			t.Fatalf("%s: open %v, sent %v", name, m.question != nil, *sent)
		}
		answers, _ := (*sent)[0]["answers"].(map[string]any)
		comment, has := (*sent)[0]["comment"].(string)
		if got := answers["touch b.txt\n\nDo you want to proceed?"]; got != tc.answer || comment != tc.comment || has != (tc.comment != "") {
			t.Errorf("%s: answer %q, comment %q (%v)", name, got, comment, has)
		}
		if m.opts.Permission != mode {
			t.Errorf("%s: the permission mode changed", name)
		}
	}
}

func TestCommentFieldIsDrawn(t *testing.T) {
	m, _ := commentPrompt(t, newModel(plainOpts()), false)
	m.width = 60
	if v := stripANSI(m.View()); !strings.Contains(v, "tab to add a comment") {
		t.Fatalf("no hint:\n%s", v)
	}
	m = pressKeys(t, m, kTab, commentRunes("please keep the old file too and "+strings.Repeat("explain why ", 60)+"END"))
	v := stripANSI(m.View())
	if !strings.Contains(v, "END█") || !strings.Contains(v, "touch b.txt") || !strings.Contains(v, "tab to close") {
		t.Fatalf("a long comment:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if n := len([]rune(l)); n > 60 {
			t.Errorf("%d cells: %q", n, l)
		}
	}
	// The daemon that would drop the comment is not offered one.
	m, _ = commentPrompt(t, newModel(plainOpts()), true)
	if m = pressKeys(t, m, kTab); m.question.comment || !strings.Contains(stripANSI(m.View()), "daemon is older") {
		t.Fatal("an old daemon's prompt offers a comment")
	}
}

func TestCommentUnderVimMode(t *testing.T) {
	m, sent := commentPrompt(t, vimModel(t, nil), false)
	m = pressKeys(t, m, kTab, commentRunes("good idea"), kEsc)
	if m.question == nil || m.question.vim.mode != vimNormal {
		t.Fatal("the first esc answered")
	}
	m = answerWith(t, m, commentRunes("0"), commentRunes("x"), kEnter)
	if len(*sent) != 1 || (*sent)[0]["comment"] != "ood idea" {
		t.Fatalf("sent %v", *sent)
	}
}

// The comment shows under the call, live, in folded calls and after /resume.
func TestCommentInTheConversation(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.startTurn()
	for _, id := range []string{"c1", "c2", "c3"} {
		mm, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": id, "command": "touch " + id}})
		m = mm.(model)
		mm, _ = m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": id, "summary": "(No output)", "comment": "about " + id}})
		m = mm.(model)
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		if v := stripANSI(m.View()); !strings.Contains(v, "You said: about "+id) {
			t.Fatalf("%s in:\n%s", id, v)
		}
	}
	row := func(result string) string {
		return stripANSI(renderTranscriptEntries(plainOpts(), m.styles, []map[string]any{
			{"role": "assistant", "tool_calls": []any{map[string]any{"id": "c1", "name": "bash", "arguments": `{"command":"touch b"}`}}},
			{"role": "tool", "tool_call_id": "c1", "name": "bash", "content": result},
		}, 100))
	}
	if got := row(`{"exit_code":0,"stdout":"","user_comment":"` + runtime.ApprovedComment + `use tabs"}`); !strings.Contains(got, "(No output)") || !strings.Contains(got, "You said: use tabs") {
		t.Errorf("yes after /resume:\n%s", got)
	}
	if got := row(`{"error":"` + runtime.DeclinedComment + `use c.txt"}`); !strings.Contains(got, "⎿  Declined") || !strings.Contains(got, "You said: use c.txt") {
		t.Errorf("no after /resume:\n%s", got)
	}
}
