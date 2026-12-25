package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// fakeGH puts a gh first in the PATH that prints what the file it returns has,
// or fails with the code in it, and notes each call.
func fakeGH(t *testing.T) (answer, calls string) {
	t.Helper()
	dir := t.TempDir()
	answer, calls = filepath.Join(dir, "answer"), filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$@\" >> '" + calls + "'\nread -r a < '" + answer + "'\ncase \"$a\" in exit*) $a;; esac\necho \"$a\"\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return answer, calls
}

func TestPullRequestInFooter(t *testing.T) {
	m := statusModel(t, "")
	m.opts.Plain = false
	m.styles = newStyles(false)
	t.Setenv("GH_HOST", "")
	t.Setenv("FORCE_HYPERLINK", "")
	t.Setenv("ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC", "")
	answer, calls := fakeGH(t)
	say := func(s string) {
		if err := os.WriteFile(answer, []byte(s+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asked := func() int {
		data, _ := os.ReadFile(calls)
		return strings.Count(string(data), "pr view")
	}
	const link = "https://github.com/o/r/pull/446"
	say(`{"number":446,"url":"` + link + `","state":"OPEN","isDraft":false,"reviewDecision":"APPROVED"}`)
	if out, err := exec.Command("sh", "-c", "git init -q && git remote add origin git@github.com:o/r.git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ask := func() string {
		t.Helper()
		m.statusMessage(m.askPR()())
		return m.View()
	}
	if view := ask(); strings.Contains(view, "446") || asked() != 0 {
		t.Fatalf("gh ran in a folder that nobody trusts (%d)", asked())
	}
	dir, _ := os.Getwd()
	q, err := config.AskAboutFolder(dir)
	if err != nil || q == nil {
		t.Fatal(q, err)
	}
	if err := q.Answer(true); err != nil {
		t.Fatal(err)
	}
	badge := "\x1b]8;;" + link + "\x1b\\"
	if view := ask(); !strings.Contains(view, badge) || !strings.Contains(stripANSI(strings.ReplaceAll(view, badge, "")), " · PR #446") || strings.Count(view, "\x1b]8;;") != 2 {
		t.Fatalf("the footer has no link: %q", view[max(0, len(view)-400):])
	}
	t.Setenv("FORCE_HYPERLINK", "0")
	if view := m.View(); strings.Contains(view, "\x1b]8") || !strings.Contains(view, "PR #446") {
		t.Error("FORCE_HYPERLINK=0 leaves the link, or takes the text")
	}
	m.width = 40
	if view := m.View(); strings.Contains(view, "PR #") {
		t.Errorf("a narrow window shows a part of it: %q", stripANSI(view))
	}
	m.width = 100

	// A push asks again at once, another command does not; a turn does after
	// a minute.
	if m.prAfter("ls") != nil || m.prAfter("git push") == nil {
		t.Error("what asks again")
	}
	was := *m
	m.sessTurns++
	if m.prDue(&was) != nil {
		t.Error("asked again within the minute")
	}
	m.status.prAt = time.Now().Add(-2 * time.Minute)
	if m.prDue(&was) == nil || m.prDue(m) != nil {
		t.Error("not asked after a turn, or without one")
	}

	for reply, want := range map[string]string{
		`{"number":446,"url":"` + link + `","state":"MERGED"}`: "", "exit 1": "", "exit 4": "gh auth login for PR status",
		`{"number":446,"url":"javascript:x","state":"OPEN"}`: "PR #446",
	} {
		say(reply)
		view := ask()
		if strings.Contains(view, "\x1b]8") || strings.Contains(view, "PR") != (want != "") || !strings.Contains(stripANSI(view), want) {
			t.Errorf("%s: %q", reply, stripANSI(view[max(0, len(view)-300):]))
		}
	}
	t.Setenv("ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC", "1")
	if m.askPR() != nil {
		t.Error("asked although only what is needed may use the network")
	}
}

// The badge comes back after the command that opened the pull request.
func TestPullRequestAfterCommand(t *testing.T) {
	m := statusModel(t, "")
	next, _ := m.Update(eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "gh pr create --fill"}}})
	*m = next.(model)
	var cmd tea.Cmd
	next, cmd = m.Update(eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "summary": "ok"}}})
	if *m = next.(model); cmd == nil || m.status.prAt.IsZero() {
		t.Error("gh is not asked after gh pr create")
	}
}
