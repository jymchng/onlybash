package tui

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func plainOpts() Options {
	return Options{
		AgentID:   "agt_1",
		Model:     "claude-sonnet-5-5",
		Mode:      core.ModeAutonomous,
		Version:   "0.1.0",
		Workspace: "/home/user/project",
		Plain:     true,
		Out:       &bytes.Buffer{},
	}
}

func TestRenderHeaderPlain(t *testing.T) {
	t.Parallel()
	got := RenderHeader(ptr(plainOpts()), 80)
	for _, want := range []string{"OnlyBash v0.1.0", "claude-sonnet-5-5", "/home/user/project"} {
		if !strings.Contains(got, want) {
			t.Fatalf("header missing %q:\n%s", want, got)
		}
	}
	for _, gone := range []string{"autonomous", "freehand"} {
		if strings.Contains(got, gone) {
			t.Fatalf("header still shows %q:\n%s", gone, got)
		}
	}
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("plain header contains ANSI: %q", got)
	}
}

func TestRenderHeaderStyledHasLogo(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.Plain = false
	got := stripANSI(RenderHeader(&o, 80))
	if !strings.Contains(got, "╚██████╔╝██║ ╚████║") || !strings.Contains(got, "── THE BASH-POWERED WORKSPACE ──") || strings.Contains(got, "▐▛███▛█") {
		t.Fatalf("missing banner:\n%s", got)
	}
	if !strings.Contains(got, "OnlyBash v0.1.0 · claude-sonnet-5-5\n/home/user/project\n") {
		t.Fatalf("facts:\n%s", got)
	}
	// Narrow windows keep the small wordmark.
	if narrow := RenderHeader(&o, 50); !strings.Contains(narrow, "╔╗") || strings.Contains(narrow, "██████") {
		t.Fatalf("narrow:\n%s", narrow)
	}
}

func TestRenderUserTurn(t *testing.T) {
	t.Parallel()
	got := RenderUserTurn(ptr(plainOpts()), "hello world")
	if !strings.HasPrefix(got, "❯ hello world") {
		t.Fatalf("got %q", got)
	}
}

// The person's messages sit on a dark band, as in Claude Code: every line
// carries the theme's background and the band is one rectangle.
func TestRenderUserTurnBackground(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)
	SetTheme("dark")
	got := RenderUserTurn(&Options{}, wrapPrompt("the quick brown fox jumps over the lazy dog", 24))
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("not wrapped: %q", got)
	}
	w := lipgloss.Width(lines[0])
	for _, l := range lines {
		if !strings.Contains(l, "48;5;236") {
			t.Fatalf("no dark background: %q", l)
		}
		if lipgloss.Width(l) != w {
			t.Fatalf("ragged band: %d vs %d in %q", lipgloss.Width(l), w, got)
		}
	}
	if plain := RenderUserTurn(ptr(plainOpts()), "hi"); plain != "❯ hi\n\n" {
		t.Fatalf("plain output changed: %q", plain)
	}
}

func TestRenderAssistantHangingIndent(t *testing.T) {
	t.Parallel()
	got := RenderAssistant(ptr(plainOpts()), "the quick brown fox jumps over the lazy dog and keeps running", 30)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "● ") {
		t.Fatalf("first line %q", lines[0])
	}
	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "  ") {
			t.Fatalf("continuation %q lacks hanging indent", l)
		}
	}
}

func TestRenderStatus(t *testing.T) {
	t.Parallel()
	got := RenderStatus(ptr(plainOpts()), "Thought", 4*time.Second, 1)
	if !strings.Contains(got, "Thought for 4s, 1 tool call") {
		t.Fatalf("got %q", got)
	}
	got = RenderStatus(ptr(plainOpts()), "Thought", 65*time.Second, 3)
	if !strings.Contains(got, "1m 5s") || !strings.Contains(got, "3 tool calls") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderCost(t *testing.T) {
	t.Parallel()
	got := RenderCost(ptr(plainOpts()), "Brewed", 18*time.Second, 12400, 0.04)
	for _, want := range []string{"Brewed for 18s", "12.4k tokens", "$0.04"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func TestRenderFooter(t *testing.T) {
	t.Parallel()
	got := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 34, 0.04, 2, false)
	if strings.Contains(got, "[AUTONOMOUS]") {
		t.Fatalf("footer repeats the mode as a chip: %q", got)
	}
	if !strings.Contains(got, "⏵⏵ auto mode on (shift+tab to cycle)") {
		t.Fatalf("missing footer text: %q", got)
	}
}

func TestRenderTool(t *testing.T) {
	t.Parallel()
	// Tool calls render as part of the conversation flow with the accent
	// bullet and a parenthesised argument preview, matching the captured
	// reference: "● Write(z.md)".
	// Tool calls render capitalised with a parenthesised argument, as in the
	// reference: "● Write(z.md)".
	got := RenderTool(ptr(plainOpts()), "bash", "ls -la")
	for _, want := range []string{"● Bash", "(ls -la)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("got %q", got)
		}
	}
	if strings.Contains(got, "⏺") {
		t.Fatalf("tool call should not use ⏺: %q", got)
	}
}

func TestRenderToolResult(t *testing.T) {
	t.Parallel()
	got := RenderToolResult(ptr(plainOpts()), "Wrote 1 line to z.md", []string{"1 hello from claude code"})
	if !strings.Contains(got, "⎿") || !strings.Contains(got, "Wrote 1 line") {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got, "hello from claude code") {
		t.Fatalf("detail missing: %q", got)
	}
}

func TestAnimFramesAdvance(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	before := m.spinnerGlyph()
	m.advanceAnimation(time.Now())
	after := m.spinnerGlyph()
	if before == after && len(AnimFrames) > 1 {
		t.Fatalf("glyph did not advance: %s -> %s", before, after)
	}
}

func TestAnimVerbStaysDuringTurn(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	initial := m.verb
	// Force the verb window to elapse.
	m.advanceAnimation(time.Now().Add(9 * time.Second))
	if m.verb != initial {
		t.Fatalf("verb changed within a turn: %s", m.verb)
	}
}

func TestAnimTipRotates(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	initial := m.tip
	m.tipStart = time.Now().Add(-2 * tipInterval)
	m.advanceAnimation(time.Now())
	if m.tip == initial {
		t.Fatalf("tip did not rotate: %s", m.tip)
	}
}

func TestFooterInterruptHintWhileRunning(t *testing.T) {
	t.Parallel()
	idle := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 1, false)
	run := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 1, true)
	if strings.Contains(idle, "esc to interrupt") {
		t.Fatalf("idle footer should not show the hint: %q", idle)
	}
	if !strings.Contains(run, "esc to interrupt") {
		t.Fatalf("running footer missing hint: %q", run)
	}
}

func TestFooterModeGlyphs(t *testing.T) {
	t.Parallel()
	auto := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 0, false)
	if !strings.Contains(auto, "⏵⏵ auto mode on") {
		t.Fatalf("auto footer: %q", auto)
	}
	for p, want := range map[core.PermissionMode]string{
		core.PermManual:      "  ⏸ manual mode on · ? for shortcuts · ← for agents",
		core.PermAcceptEdits: "  ⏵⏵ accept edits on (shift+tab to cycle) · ← for agents",
		core.PermPlan:        "  ⏸ plan mode on (shift+tab to cycle) · ← for agents",
		core.PermBypass:      "  ⏵⏵ bypass permissions on (shift+tab to cycle) · ← for agents",
	} {
		if got := footerStatusText(footerState{Perm: p}); got != want {
			t.Errorf("%s footer = %q, want %q", p, got, want)
		}
	}
}

func TestRenderEvent(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	if got := RenderEvent(&o, &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "go test"}}); !strings.Contains(got, "Bash") {
		t.Fatalf("tool.start: %q", got)
	}
	if got := RenderEvent(&o, &core.Event{Type: "task.failed", Data: map[string]any{}}); !strings.Contains(got, "failed") {
		t.Fatalf("task.failed: %q", got)
	}
	if got := RenderEvent(&o, &core.Event{Type: "unrelated"}); got != "" {
		t.Fatalf("unexpected output %q", got)
	}
}

func TestHumanTokens(t *testing.T) {
	t.Parallel()
	cases := map[int64]string{
		950:     "950",
		12400:   "12.4k",
		1500000: "1.5M",
	}
	for in, want := range cases {
		if got := humanTokens(in); got != want {
			t.Fatalf("%d: got %q want %q", in, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()
	got := wrap("aaa bbb ccc ddd", 7)
	if got != "aaa bbb\nccc ddd" {
		t.Fatalf("got %q", got)
	}
}

func TestNextMode(t *testing.T) {
	t.Parallel()
	if got := nextMode(core.ModeGuided); got != core.ModeAdaptive {
		t.Fatalf("guided -> %s", got)
	}
	if got := nextMode(core.ModeAutonomous); got != core.ModeGuided {
		t.Fatalf("autonomous -> %s", got)
	}
}

func TestFooterNamesModeOnce(t *testing.T) {
	t.Parallel()
	got := footerStatusText(footerState{Perm: core.PermPlan})
	if strings.Count(got, "plan") != 1 {
		t.Fatalf("got %q", got)
	}
}

func TestPlainForcedRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if !plainForced(&bytes.Buffer{}) {
		t.Fatal("NO_COLOR should force plain output")
	}
}

func TestNonTerminalOutput(t *testing.T) {
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if isTTY(file) || isTTY(&bytes.Buffer{}) {
		t.Fatal("headless output classified as a terminal")
	}
}

func TestViewHasFramingRules(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	m := newModel(o)
	m.width, m.height = 80, 30
	view := m.View()
	if !strings.Contains(view, "----") && !strings.Contains(view, "─") {
		t.Fatalf("input frame missing:\n%s", view)
	}
	if !strings.Contains(view, "❯") {
		t.Fatalf("prompt marker missing:\n%s", view)
	}
}

// TestNewModelSeedsAnimation guards against an empty working label on the
// first frame: the spinner must never render as "· …".
func TestNewModelSeedsAnimation(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	if m.verb == "" {
		t.Fatal("verb must be seeded at construction")
	}
	if m.tip == "" {
		t.Fatal("tip must be seeded at construction")
	}
}

// TestPlainInputFrameStripsANSI guards the plain renderer against the
// textinput view carrying cursor escape sequences.
func TestPlainInputFrameStripsANSI(t *testing.T) {
	t.Parallel()
	got := RenderInputFrame(ptr(plainOpts()), "\x1b[7m❯ \x1b[0mhello", 60, core.ModeAutonomous, false, 0)
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("plain frame contains ANSI: %q", got)
	}
	if !strings.Contains(got, "hello") {
		t.Fatalf("plain frame lost the text: %q", got)
	}
}

// TestFooterAgentsBadge matches the reference: a live agent count renders as
// "← N agents" ("← 1 agent" singular), and with nothing else running the
// reference reads "← for agents" (captured in cc-22-agents-hub.txt).
func TestFooterAgentsBadge(t *testing.T) {
	t.Parallel()
	with := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 3, false)
	if !strings.Contains(with, "← 3 agents") {
		t.Fatalf("missing badge: %q", with)
	}
	without := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 0, false)
	if !strings.Contains(without, "← for agents") {
		t.Fatalf("zero peers should read \"← for agents\": %q", without)
	}
	if one := RenderFooter(ptr(plainOpts()), core.ModeAutonomous, 0, 0, 1, false); !strings.Contains(one, "← 1 agent") || strings.Contains(one, "1 agents") {
		t.Fatalf("singular badge: %q", one)
	}
}

// TestInputIsBottomAnchored matches the reference layout: with a short
// transcript the input frame sits at the bottom of the viewport, not directly
// under the header.
func TestInputIsBottomAnchored(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 30
	view := strings.Split(m.View(), "\n")

	// Find the upper rule (the line above the prompt) and the footer.
	ruleIdx := -1
	for i, line := range view {
		if strings.HasPrefix(line, "----") {
			ruleIdx = i
			break
		}
	}
	if ruleIdx < 0 {
		t.Fatalf("no input rule in view:\n%s", strings.Join(view, "\n"))
	}
	// The frame should start well below the header (header ends at line 4).
	if ruleIdx < 5 {
		t.Fatalf("input frame at line %d: not bottom-anchored enough", ruleIdx)
	}
}

// On a narrow terminal the cycling hint goes before anything is cut, so the
// "← for agents" affordance (a click target) stays whole.
func TestFooterDropsCycleHintFirst(t *testing.T) {
	fs := footerState{Running: true}
	full := footerStatusText(fs)
	if got := footerLine(fs, 200); got != full {
		t.Fatalf("wide: %q", got)
	}
	got := footerLine(fs, 65)
	if got != "  ⏵⏵ auto mode on · esc to interrupt · ← for agents" {
		t.Fatalf("narrow: %q", got)
	}
	if col, end := footerAgentsSpan(fs, 65); col < 0 || got[len(got)-len("← for agents"):] != "← for agents" || end-col != 12 {
		t.Fatalf("span %d-%d", col, end)
	}
}

// TestFooterHighlightsFocusedShells: ↓ onto "1 shell" hides the input's
// cursor, so the count itself must show the focus (reverse video).
func TestFooterHighlightsFocusedShells(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)

	o := Options{}
	focused := renderFooter(&o, footerState{Shells: 2, BgFocus: true}, 0)
	want := footerShellFocus.Render("2 shells")
	if !strings.Contains(focused, want) || !strings.Contains(want, "\x1b[") {
		t.Fatalf("focused footer lacks highlighted count %q:\n%q", want, focused)
	}
	idle := renderFooter(&o, footerState{Shells: 2}, 0)
	if strings.Contains(idle, want) {
		t.Fatalf("unfocused footer highlights the count:\n%q", idle)
	}
}

// TestShortDurationSpacesUnits: "4m 58s", not "4m58s", as Claude Code.
func TestShortDurationSpacesUnits(t *testing.T) {
	for d, want := range map[time.Duration]string{
		4 * time.Second:                "4s",
		4*time.Minute + 58*time.Second: "4m 58s",
		5 * time.Minute:                "5m 0s",
		time.Hour + 2*time.Minute:      "1h 2m",
	} {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
