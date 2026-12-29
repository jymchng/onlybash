package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/tui"
)

func parseRunFlags(t *testing.T, args ...string) *runFlags {
	t.Helper()
	r, fs := &runFlags{}, flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	r.define(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRunFlagsThatCannotBeUsed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		want, format string
		printing     bool
		args         []string
	}{
		{"must be host or none", "text", true, []string{"--permission-prompts", "never"}},
		{"--permission-prompts requires --print", "text", false, []string{"--permission-prompts", "none"}},
		{"--betas requires --print", "text", false, []string{"--betas", "a"}},
		{"is not the name of a beta", "text", true, []string{"--betas", "a\nX-Evil: 1"}},
		{"requires --print", "text", false, []string{"--append-subagent-system-prompt", "a"}},
		{"cannot be used together", "text", true, []string{"--append-subagent-system-prompt", "a", "--append-subagent-system-prompt-file", "b"}},
		{"--append-subagent-system-prompt-file: open /no/such", "text", true, []string{"--append-subagent-system-prompt-file", "/no/such"}},
		{"--init-only runs the hooks alone", "text", false, []string{"--init"}},
		{"cannot be used together", "text", true, []string{"--init", "--maintenance"}},
		{"starts no conversation", "json", true, []string{"--init-only"}},
		{"stream-json", "json", true, []string{"--include-hook-events"}},
		{"stream-json", "text", true, []string{"--forward-subagent-text"}},
	} {
		if err := parseRunFlags(t, c.args...).check(c.printing, c.format); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.args, err)
		}
	}
	if err := parseRunFlags(t).check(false, "text"); err != nil {
		t.Error(err)
	}
}

func TestRunFlagsReachTheTask(t *testing.T) {
	t.Setenv("ONLYBASH_FORWARD_SUBAGENT_TEXT", "")
	file := filepath.Join(t.TempDir(), "rules.txt")
	if err := os.WriteFile(file, []byte("Cite paths."), 0o600); err != nil {
		t.Fatal(err)
	}
	r := parseRunFlags(t, "--safe-mode", "--betas", "a, b", "--permission-prompts", "none", "--append-subagent-system-prompt-file", file,
		"--maintenance", "--include-hook-events", "--forward-subagent-text", "--exclude-dynamic-system-prompt-sections")
	if err := r.check(true, "stream-json"); err != nil {
		t.Fatal(err)
	}
	o := tui.Options{PrintResult: true, OutputFormat: "stream-json", PermissionPromptTool: "mcp__a__b"}
	r.options(&o)
	md := tui.TaskMetadata(&o)
	for k, want := range map[string]string{"safe_mode": "true", "betas": "a,b", "permission_prompts": "none", "permission_prompt_tool": "",
		"append_subagent_system_prompt": "Cite paths.", "exclude_dynamic_system_prompt_sections": "true", "setup": "maintenance", "setup_only": "", "hook_events": "true"} {
		if md[k] != want {
			t.Errorf("%s: %q, want %q", k, md[k], want)
		}
	}
	if !o.ForwardSubagents {
		t.Error("subagents are not followed")
	}
	o = tui.Options{Out: os.Stdout}
	parseRunFlags(t, "--init-only").options(&o)
	if !o.SetupOnly || o.Setup != "init" || !o.NoPersistence || o.Out != io.Discard {
		t.Errorf("--init-only: %+v", o)
	}
}

func TestToolsThatDoNotExistAreNamed(t *testing.T) {
	t.Parallel()
	for spec, want := range map[string]string{
		"": "", "none": "", "Bash,Read Agent,mcp__a__b web_fetch,KillShell": "",
		"Bash,Bsh,Grep": "--tools: OnlyBash has no tool named Bsh (did you mean Bash?), Grep",
	} {
		if got := strings.Join(toolNote(spec), "\n"); got != want {
			t.Errorf("%q: %q, want %q", spec, got, want)
		}
	}
}

// `onlybash attach` and `onlybash agents` define none of these flags, and
// crashed at their start.
func TestRunFlagsOfACommandWithoutThem(t *testing.T) {
	t.Parallel()
	o := tui.Options{InputFormat: "text", OutputFormat: "text"}
	given := runFlags{prompts: "host"}
	given.options(&o)
	if o.HostAnswers || o.RefusePrompts || o.SetupOnly {
		t.Errorf("%+v", o)
	}
}
