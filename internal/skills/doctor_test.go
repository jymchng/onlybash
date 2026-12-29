package skills

import (
	"strings"
	"testing"
	"time"
)

// A plugin is named when none of its skills ran for a month.
func TestIdlePlugins(t *testing.T) {
	now := time.Now()
	of := func(plugin, name string) Cost {
		return Cost{Skill: Skill{Name: plugin + ":" + name, Plugin: plugin}}
	}
	costs := []Cost{of("never", "a"), of("busy", "a"), of("busy", "b"), of("old", "a"), of("unsure", "a"), {Skill: Skill{Name: "mine"}}}
	uses := &Uses{Since: now.AddDate(0, -3, 0), Count: map[string]int{"unsure:a": 2}}
	uses.Add("old:a", now.AddDate(0, 0, -40))
	uses.Add("busy:b", now.AddDate(0, 0, -20))
	if got := strings.Join(IdlePlugins(costs, uses, now), " "); got != "never old" {
		t.Errorf("idle: %q", got)
	}
	if text := CostSummary(costs, uses); !strings.Contains(text, "Plugins with no skill used in the last 30 days: never, old.") {
		t.Error(text)
	}
	uses.Since = now.AddDate(0, 0, -5)
	if got := IdlePlugins(costs, uses, now); got != nil {
		t.Errorf("after five days of counting: %v", got)
	}
}

// Card #426: the unused skills that cost something first, the dearest of them
// at the top, and each with the price of the line that the model really gets.
func TestCostReport(t *testing.T) {
	long := strings.Repeat("words ", 40)
	list := []Skill{
		{Name: "used-dear", Description: long + long, Scope: ScopeUser, ModelInvocable: true},
		{Name: "cheap", Description: "x", Scope: ScopeProject, ModelInvocable: true},
		{Name: "team:dear", Description: long, Scope: ScopePlugin, Plugin: "team", ModelInvocable: true},
		{Name: "short", Description: long, Scope: ScopeUser, ModelInvocable: true, Mode: ModeNameOnly},
		{Name: "mine", Description: long, Scope: ScopeUser},
		{Name: "gone", Description: long, Scope: ScopeUser, ModelInvocable: true, Mode: ModeOff},
		{Name: "go-files", Description: long, Scope: ScopeUser, ModelInvocable: true, Paths: "*.go"},
		{Name: "flow", Scope: ScopeUser, Workflow: true},
	}
	list = WithBundled(list, nil)
	uses := &Uses{Since: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), Count: map[string]int{"used-dear": 12, "mine": 1}}
	var got []string
	for _, c := range Costs(list, uses) {
		got = append(got, c.Skill.Name+"|"+c.Price()+"|"+c.Used())
	}
	want := "team:dear|~60 tokens|never used, cheap|< 20 tokens|never used, short|< 20 tokens|never used, used-dear|~120 tokens|used 12 times, " +
		"go-files|only with its files|never used, gone|off|never used, mine|not listed|used once"
	if s := strings.Join(got, ", "); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	text := CostReport(list, uses)
	for _, w := range []string{"Skills: 7.", "Never used but listed: 3, counted on this computer since 2026-12-01", `{"skillOverrides": {"team:dear": "off"}}`, "onlybash plugin disable team"} {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in\n%s", w, text)
		}
	}
	if s := CostReport(list, nil); strings.Contains(s, "never used") || !strings.Contains(s, "not counted here") {
		t.Errorf("without counts:\n%s", s)
	}
	if s := CostReport(WithBundled(nil, nil), uses); !strings.HasPrefix(s, "No skills of your own") {
		t.Error(s)
	}
}
