package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

var kHome, kLeft = tea.KeyMsg{Type: tea.KeyHome}, tea.KeyMsg{Type: tea.KeyLeft}

// shownDraft is the whole prompt with a bar where the caret is.
func shownDraft(m *model) string {
	d := m.draftState()
	return strings.Join(append([]string{d.before + "|" + d.after}, d.tail...), "\n")
}

func caretModel(t *testing.T) model {
	t.Helper()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.files = []string{"main.go", "docs/guide.md"}
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: []skills.Skill{
		{Name: "look-over", Description: "x", Scope: skills.ScopeUser, UserInvocable: true},
	}}})
	return m
}

// What a menu completes ends at the caret: the text behind it is the
// person's, and stays.
func TestCompletionKeepsWhatIsBehindTheCaret(t *testing.T) {
	const text = "explore this machine"
	for _, c := range []struct{ name, draft, typed, tab, enter string }{
		{"command at the front", text, "/con", "/config |" + text, ""},
		{"command typed in full", text, "/config", "/config |" + text, ""},
		{"alias typed in full", text, "/settings", "/config |" + text, ""},
		{"only the slash", text, "/", "", ""},
		{"space already there", " " + text, "/con", "/config |" + text, ""},
		{"several spaces", "   " + text, "/con", "/config |" + text, ""},
		{"skill", text, "/look", "/look-over |" + text, ""},
		{"wide letters", "日本語 é text", "/con", "/config |日本語 é text", ""},
		{"file", text, "@mai", "@main.go |" + text, ""},
		{"file before a mention", "read @docs/guide.md", "@mai", "@main.go |read @docs/guide.md", ""},
		{"command before a mention", "read @docs/guide.md", "/con", "/config |read @docs/guide.md", ""},
		{"emoji", text, ":hear", "❤️|" + text, ""},
	} {
		for _, key := range []tea.KeyMsg{kTab, kEnter} {
			m := typeText(t, caretModel(t), c.draft)
			m = typeText(t, pressKeys(t, m, kHome), c.typed)
			before := shownDraft(&m)
			m = pressKeys(t, m, key)
			want := c.tab
			if want == "" { // whatever the first row is, the text is there
				want = strings.SplitAfter(shownDraft(&m), "|")[0] + c.draft
			}
			if got := shownDraft(&m); got != want || m.running {
				t.Errorf("%s, %s: %q became %q, want %q; sent: %v", c.name, key, before, got, want, m.running)
			}
			if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlUnderscore}); shownDraft(&m) != before {
				t.Errorf("%s, %s: undone it is %q, want %q", c.name, key, shownDraft(&m), before)
			}
		}
	}
}

func TestCompletionInTheMiddle(t *testing.T) {
	for _, c := range []struct{ before, behind, typed, want string }{
		{"please ", "this machine", "/con", "please /config |this machine"},
		{"please", " this machine", " /con", "please /config |this machine"},
		{"look at ", "and say", "@mai", "look at @main.go |and say"},
		{"I ", " it", ":hear", "I ❤️| it"},
	} {
		m := typeText(t, caretModel(t), c.before+c.behind)
		for range []rune(c.behind) {
			m = pressKeys(t, m, kLeft)
		}
		if m = pressKeys(t, typeText(t, m, c.typed), kTab); shownDraft(&m) != c.want {
			t.Errorf("%q in %q|%q became %q, want %q", c.typed, c.before, c.behind, shownDraft(&m), c.want)
		}
	}
}

// The caret in a name that is there in full completes nothing: Enter sends.
func TestCaretInsideAFinishedWord(t *testing.T) {
	for _, text := range []string{"what does /status", "read @main.go", "read @main.go, please"} {
		m := typeText(t, caretModel(t), text)
		for range len(text) - strings.IndexAny(text, "/@") - 4 {
			m = pressKeys(t, m, kLeft)
		}
		if m.menuOpen || m.mentionOpen {
			t.Errorf("%q: a menu is open at %q", text, shownDraft(&m))
		}
		if m = pressKeys(t, m, kEnter); !m.running {
			t.Errorf("%q was not sent: %q", text, shownDraft(&m))
		}
	}
}

// A pasted block behind the caret keeps its token and its content.
func TestCompletionBeforeAPaste(t *testing.T) {
	block := strings.Repeat("a line\n", 9)
	m := pressKeys(t, caretModel(t), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(block), Paste: true})
	token := m.input.Value()
	m = pressKeys(t, typeText(t, pressKeys(t, m, kHome), "/con"), kTab)
	if got := shownDraft(&m); got != "/config |"+token || m.expandPastes(m.composedInput()) != "/config "+strings.TrimRight(block, "\n") && m.expandPastes(m.composedInput()) != "/config "+block {
		t.Errorf("%q, which is %q", got, m.expandPastes(m.composedInput()))
	}
}

// The other lines of a prompt stay as they are.
func TestCompletionInAPromptOfSeveralLines(t *testing.T) {
	for _, key := range []tea.KeyMsg{kTab, kEnter} {
		m := caretModel(t)
		m.setInputLines("first line", "second line")
		m = pressKeys(t, typeText(t, pressKeys(t, m, kHome), "/con"), key)
		if got := shownDraft(&m); got != "first line\n/config |second line" {
			t.Errorf("%s: last line: %q", key, got)
		}
		m = caretModel(t)
		m.setInputLines("first line", "second line")
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyUp}, kHome)
		if m = pressKeys(t, typeText(t, m, "@mai"), key); shownDraft(&m) != "@main.go |first line\nsecond line" {
			t.Errorf("%s: first line: %q", key, shownDraft(&m))
		}
	}
}

func TestCdKeepsWhatIsBehindTheCaret(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "source", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	from := filepath.ToSlash(dir) + "/"
	for behind, want := range map[string]string{"/deep": "source|/deep", "explore": "source/| explore"} {
		m := caretModel(t)
		m.input.SetValue("/cd " + from + behind)
		m.input.SetCursor(len("/cd " + from))
		if m = pressKeys(t, typeText(t, m, "sou"), kTab); shownDraft(&m) != "/cd "+from+want {
			t.Errorf("%q, want it to end in %q", shownDraft(&m), want)
		}
	}
}

func TestClickKeepsWhatIsBehindTheCaret(t *testing.T) {
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.typed("explore this machine")
		u.key(kHome)
		u.typed("/con")
		name := filterSlash("/con")[1].Name
		u.press(name+" ", 1)
		if got := shownDraft(&u.m); got != name+" |explore this machine" {
			t.Errorf("%d columns: the click left %q", width, got)
		}
	}
}
