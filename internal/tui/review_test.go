package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestReviewScopeIsShown(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	data := map[string]any{"what": "the changes since main", "files": 2.0, "untracked": 1.0, "left_out": 0.0, "limit_bytes": 120000.0}
	mm, _ := m.handleEvent(&core.Event{Type: "review.scope", Data: data})
	if h := strings.Join(mm.history, "\n"); !strings.Contains(h, "Reviewing the changes since main · 3 files") || strings.Contains(h, "too large") {
		t.Errorf("shown: %q", h)
	}
	data["left_out"], data["left_out_names"] = 7.0, []any{"a.go", "b\x1b[31m.go"}
	if cut := ReviewCut(data); !strings.Contains(cut, "itself: a.go, b.go, 5 more (at most 120 kB") {
		t.Errorf("cut: %q", cut)
	}
	// Nothing of it may be clipped at the edge of a narrow terminal.
	m.width = 40
	data["left_out_names"] = []any{strings.Repeat("long/", 20) + "end.go"}
	notice := stripANSI(layoutText(m.reviewNotice(data), 40))
	for _, l := range strings.Split(notice, "\n") {
		if lipgloss.Width(l) > 40 {
			t.Errorf("too wide: %q", l)
		}
	}
	if flat := strings.Join(strings.Fields(notice), ""); !strings.Contains(flat, strings.Repeat("long/", 20)+"end.go,6more") {
		t.Errorf("lost: %q", flat)
	}
}

// What counts for a review besides the diff is said: the REVIEW.md files, and
// the choices of an earlier one.
func TestReviewSaysWhatCounts(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	data := map[string]any{"what": "the changes since main", "files": 2.0, "rules": []any{"REVIEW.md", "sub/REVIEW.md"}, "rules_from": "origin/main",
		"rules_left_out": []any{"big/REVIEW.md"}, "reused": []any{"high effort", "--max-findings 5"}}
	got := strings.Join(strings.Fields(stripANSI(m.reviewNotice(data))), " ")
	for _, want := range []string{"2 files · by REVIEW.md, sub/REVIEW.md of origin/main", "Reusing high effort and --max-findings 5, typed last time", "⚠ Too large, so not followed: big/REVIEW.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
}

// The menu has the bundled reviews; the /skills panel only the person's own.
func TestBundledSkillsInMenuAndClosedInPanel(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	list := skills.WithBundled([]skills.Skill{{Name: "hello", Scope: skills.ScopeUser, UserInvocable: true}}, nil)
	m.skillsPanel = &skillsSheet{loading: true}
	m.applySkills(skillsLoadedMsg{list: &client.SkillList{Skills: list}, show: true})
	if len(m.skillCmds) != 14 {
		t.Errorf("menu: %+v", m.skillCmds)
	}
	if v := m.View(); !strings.Contains(v, "1 skill") || !strings.Contains(v, plural(len(list)-1, "", "bundled skills")+" · → to open") || strings.Contains(v, "code-review") {
		t.Errorf("panel:\n%s", v)
	}
}

// A resumed conversation shows the command, not the prompt made from it.
func TestResumedReviewShowsTheCommand(t *testing.T) {
	o := plainOpts()
	st := newModel(o).styles
	got := renderTranscriptEntries(&o, st, []map[string]any{{"role": "user", "content": "<command-name>/code-review</command-name>\n<command-args>HEAD</command-args>\nReview\n<diff>"}}, 80)
	if !strings.Contains(got, "/code-review HEAD") || strings.Contains(got, "diff") {
		t.Errorf("shown: %q", got)
	}
}
