package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/shell"
)

const inPowerShell = `,"shell":"powershell"`

func TestPowerShellHook(t *testing.T) {
	if shell.PowerShell() == "" {
		t.Skip("no PowerShell here")
	}
	const ps1 = "$in = [Console]::In.ReadToEnd() | ConvertFrom-Json\n[Console]::Error.WriteLine(\"no: ü \" + $in.tool_input.command)\nexit 2\n"
	for name, c := range map[string]struct {
		command, extra string
		decision       Decision
		reason         string
	}{
		"a script that refuses": {`& "$env:CLAUDE_PROJECT_DIR\hooks\check.ps1"`, "", Block, "no: ü ls"},
		"the braces of bash":    {`& "${CLAUDE_PROJECT_DIR}/hooks/check.ps1"`, "", Block, "no: ü ls"},
		"JSON":                  {`@{hookSpecificOutput=@{permissionDecision="deny";permissionDecisionReason="r"}} | ConvertTo-Json`, "", Block, "r"},
		"success":               {`Write-Output hi`, `,"onFailure":"block"`, None, ""},
		"an error":              {`throw "x"`, `,"onFailure":"block"`, Block, "code 1"},
	} {
		w := newWorld(t)
		w.write("hooks/check.ps1", ps1)
		r := w.ready(hook(PreToolUse, "", command(c.command)+inPowerShell+c.extra))
		if out := r.Run(context.Background(), bashRequest(PreToolUse, "ls"), new(log).emit); out.Decision != c.decision || !strings.Contains(out.Reason, c.reason) {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

// The approval pins the script however PowerShell spells its path, and one
// from before these hooks ran does not cover them.
func TestPowerShellHookApproval(t *testing.T) {
	if runtime.GOOS != "windows" { // the test needs only a name on the PATH
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "pwsh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	const settings = ".onlybash/settings.json"
	for _, line := range []string{
		`& "$env:CLAUDE_PROJECT_DIR\hooks\check.ps1"`, `& "${env:claude_project_dir}\hooks\check.ps1"`,
		`& "${CLAUDE_PROJECT_DIR}/hooks/check.ps1"`, `.\hooks\check.ps1 -Strict`, "& hooks\\che`ck.ps1",
	} {
		w := newWorld(t)
		w.write("hooks/check.ps1", "exit 0")
		w.write(settings, hook(PreToolUse, "", command(line)+inPowerShell))
		w.approve(config.ScopeProject)
		if got := w.source(config.ScopeProject); got.Status != StatusApproved || len(got.Files) != 1 {
			t.Errorf("%s: %s, pinned %v", line, got.Status, got.Files)
		}
		w.write("hooks/check.ps1", "exit 2")
		if got := w.source(config.ScopeProject); got.Status != StatusChanged {
			t.Errorf("%s: the script changed and the hook is %s", line, got.Status)
		}
	}

	w := newWorld(t)
	w.write(settings, hook(PreToolUse, "", command("exit 0")+inPowerShell))
	src := w.source(config.ScopeProject)
	if err := Decide(src, Approved); err != nil {
		t.Fatal(err)
	}
	var file struct{ Hooks json.RawMessage }
	data, _ := os.ReadFile(filepath.Join(w.project, settings))
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	canon, err := canonical(file.Hooks)
	if err != nil {
		t.Fatal(err)
	}
	if err := changeStore(func(s *approvals) { s.Approvals[0].Hash = contentHash(1, s.Approvals[0].File, canon) }); err != nil {
		t.Fatal(err)
	}
	if h := w.source(config.ScopeProject).Handlers[0]; h.State != StateUnapproved || !strings.Contains(h.Problem, "PowerShell") {
		t.Errorf("an approval from before covers it: %+v", h)
	}

	t.Setenv("PATH", t.TempDir())
	if h := parse(canon)[0]; h.State != StateUnsupported || !strings.Contains(h.Problem, "pwsh") {
		t.Errorf("without PowerShell: %+v", h)
	}
}

// An approval from before OnlyBash ran an event does not cover its PowerShell
// hooks either.
func TestPowerShellHookOfANewerEvent(t *testing.T) {
	h := Handler{Event: WorktreeRemove, Shell: powerShell}
	if h.version() != eventVersion(WorktreeRemove) || h.newKind() != WorktreeRemove {
		t.Errorf("version %d, %s", h.version(), h.newKind())
	}
	if h.Event = PreToolUse; h.version() != 9 || h.newKind() != "PowerShell" {
		t.Errorf("version %d, %s", h.version(), h.newKind())
	}
}
