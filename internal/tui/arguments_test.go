package tui

import (
	"strings"
	"testing"
)

func argLines(m *model, width int) string {
	if !m.argumentsOpen() {
		return ""
	}
	return strings.TrimRight(stripANSI(m.drawArguments(width)), "\n")
}

// Card #539: "/effort " lists the levels as Claude Code 2.1.355 does. The
// lists are its screens.
func TestEffortArguments(t *testing.T) {
	m := effortModel(t, "")
	m.opts.Model = "claude-opus-5-5"
	m.width, m.height = 100, 40
	is := func(what string, width int, want ...string) {
		t.Helper()
		if got := argLines(&m, width); got != strings.Join(want, "\n") {
			t.Fatalf("%s:\n%s\nwant\n%s", what, got, strings.Join(want, "\n"))
		}
	}
	m = typeText(t, m, "/effort")
	m = typeText(t, m, " ")
	is("nothing typed", 100,
		"    low         Quick, straightforward implementation with minimal overhead",
		"    medium      Balanced approach with standard implementation and testing",
		"    high        Comprehensive implementation with extensive testing and documentation",
		"    xhigh       Deeper reasoning than high, just below maximum (on supported models)")
	if m.menuSel != -1 || m.commandArgumentHint() == "" {
		t.Fatalf("row %d, hint %q", m.menuSel, m.commandArgumentHint())
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "    low         Quick") || !strings.Contains(view, "[low|medium|high") {
		t.Fatalf("%s", view)
	}
	is("nothing typed", 40,
		"    low         Quick, straightforward",
		"                implementation with m…",
		"    medium      Balanced approach with",
		"                standard implementati…")
	m = pressAll(t, m, "down", "down", "down", "down")
	is("the fourth", 100,
		"    medium      Balanced approach with standard implementation and testing",
		"    high        Comprehensive implementation with extensive testing and documentation",
		"  ❯ xhigh       Deeper reasoning than high, just below maximum (on supported models)",
		"    max         Maximum capability with deepest reasoning. May use excessive tokens resulting in",
		"                long response times or overthinking. Use sparingly for the hardest tasks.")
	m = pressAll(t, m, "down")
	is("the fifth", 60,
		"    xhigh       Deeper reasoning than high, just below",
		"                maximum (on supported models)",
		"  ❯ max         Maximum capability with deepest reasoning.",
		"                May use excessive tokens resulting in lon…",
		"    auto        Use the default level")
	m = pressAll(t, m, "down", "down")
	is("the last", 100,
		"    xhigh       Deeper reasoning than high, just below maximum (on supported models)",
		"    max         Maximum capability with deepest reasoning. May use excessive tokens resulting in",
		"                long response times or overthinking. Use sparingly for the hardest tasks.",
		"    auto        Use the default level",
		"  ❯ ultracode   Dynamic workflows on every task, this session only")
	is("the last", 60,
		"    max         Maximum capability with deepest reasoning.",
		"                May use excessive tokens resulting in lon…",
		"    auto        Use the default level",
		"  ❯ ultracode   Dynamic workflows on every task, this",
		"                session only")
	if m = pressAll(t, m, "down"); m.menuSel != 0 {
		t.Fatalf("down from the last: row %d", m.menuSel)
	}
	if m = pressAll(t, m, "up"); m.menuSel != 6 {
		t.Fatalf("up from the first: row %d", m.menuSel)
	}
	if m = pressAll(t, m, "tab"); m.input.Value() != "/effort ultracode" || m.menuOpen {
		t.Fatalf("tab: %q", m.input.Value())
	}
}

func TestArgumentsWhileTyping(t *testing.T) {
	for typed, want := range map[string]string{
		"/effort m": "medium max", "/effort M": "medium max", "/effort  xh": "xhigh", "/effort high": "", "/effort zz": "",
		"/effort high ": "", "/effort low --session": "", "fix /effort ": "", "/effort": "", "/effortx ": "", "/compact ": "",
	} {
		m := effortModel(t, "")
		m.opts.Model = "claude-opus-5-5"
		m = typeText(t, m, typed)
		var got []string
		if m.argumentsOpen() {
			for _, r := range m.argumentList().rows {
				got = append(got, r.word)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
	// Completing the name opens it, Esc closes it until something is typed.
	m := effortModel(t, "")
	m.opts.Model = "claude-opus-5-5"
	m = pressAll(t, typeText(t, m, "/eff"), "tab")
	if m.input.Value() != "/effort " || !m.argumentsOpen() {
		t.Fatalf("%q, open %t", m.input.Value(), m.menuOpen)
	}
	if m = pressAll(t, m, "esc"); m.menuOpen || m.input.Value() != "/effort " {
		t.Fatalf("esc: open %t, %q", m.menuOpen, m.input.Value())
	}
	if m = typeText(t, m, "l"); !m.argumentsOpen() {
		t.Error("not open again")
	}
	if m = pressAll(t, m, "left"); m.menuOpen {
		t.Error("open with the cursor inside the word")
	}
	// A skill of that name has words of its own.
	m = effortModel(t, "")
	m.skillCmds = []slashCommand{{Name: "/effort", Skill: true}}
	if m = typeText(t, m, "/effort "); m.menuOpen {
		t.Error("a skill has the list of the command")
	}
}

func TestEnterOnArguments(t *testing.T) {
	open := func(keys ...string) model {
		m := effortModel(t, "")
		m.opts.Model = "claude-opus-5-5"
		return pressAll(t, typeText(t, m, "/effort "), keys...)
	}
	if m := open("enter"); m.info == nil || m.info.effort == nil {
		t.Error("with no row marked Enter does not open the slider")
	}
	if m := open("down", "down", "enter"); m.opts.Effort != "medium" || m.info != nil || m.input.Value() != "" {
		t.Errorf("the marked row: effort %q, left %q", m.opts.Effort, m.input.Value())
	}
	m := effortModel(t, "")
	if m = pressAll(t, typeText(t, m, "/effort turbo"), "enter"); m.opts.Effort != "turbo" {
		t.Errorf("a level of one's own: %q", m.opts.Effort)
	}
}

// The levels are those of the slider: dim where the model takes another one,
// none above maxEffortLevel.
func TestEffortArgumentsOfAModel(t *testing.T) {
	m := effortModel(t, `{"maxEffortLevel":"medium"}`)
	m = typeText(t, m, "/effort ")
	const above = "    Nothing above medium: maxEffortLevel in the settings."
	got := argLines(&m, 100)
	if strings.Contains(got, "xhigh") || strings.Contains(got, " max ") || !strings.Contains(got, "  medium ") || !strings.HasSuffix(got, above) {
		t.Errorf("limit:\n%s", got)
	}
	m = typeText(t, m, "ma")
	if got := argLines(&m, 100); got != above {
		t.Errorf("a level above the limit:\n%s", got)
	}
	m = pressAll(t, m, "tab", "down")
	if m.input.Value() != "/effort ma" {
		t.Errorf("%q", m.input.Value())
	}
	m = effortModel(t, "")
	m.provider, m.opts.Model = "anthropic", "claude-opus-4-6"
	m = typeText(t, m, "/effort x")
	if got := argLines(&m, 100); !strings.HasPrefix(got, "    xhigh   xhigh runs as ") {
		t.Errorf("a level the model does not take:\n%s", got)
	}
}

func TestClickOnAnArgument(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for _, width := range []int{100, 60} {
		u := newMouser(t, width)
		u.typed("/effort ")
		u.press("medium  ", 1)
		if u.m.opts.Effort != "medium" || u.m.input.Value() != "" {
			t.Errorf("%d columns: effort %q, left %q", width, u.m.opts.Effort, u.m.input.Value())
		}
	}
}

// A command begun behind another one has the command menu, also behind one
// with a list of its own.
func TestCommandMenuBehindACommand(t *testing.T) {
	menus := 0
	for _, c := range slashCommands {
		m := newModel(plainOpts())
		m.width, m.height = 100, 30
		m = typeText(t, m, c.Name+" /stat")
		if m.argumentsOpen() {
			t.Errorf("%s: taken for a list of arguments", c.Name)
		}
		if !m.menuOpen {
			continue
		}
		menus++
		if view := stripANSI(m.View()); !strings.Contains(view, "/status") {
			t.Errorf("%s: no /status in\n%s", c.Name, view)
		}
		if m = pressAll(t, m, "tab"); m.input.Value() != c.Name+" /status" || m.menuOpen {
			t.Errorf("%s: tab left %q, open %t", c.Name, m.input.Value(), m.menuOpen)
		}
	}
	if menus < 2 {
		t.Errorf("the menu opened behind %d commands", menus)
	}
}
