package plugins

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const watchLog = `[{"name":"log","command":"tail -F \"${CLAUDE_PROJECT_DIR}/app.log\"","description":"App log"},
	{"name":"ci","command":"${CLAUDE_PLUGIN_ROOT}/scripts/ci.sh","description":"CI runs","when":"on-skill-invoke:deploy"}]`

func TestMonitorsAreRead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		files   map[string]string
		want    string // names, and the skill of those that wait for one
		problem string
	}{
		"the usual file": {files: map[string]string{"monitors/monitors.json": watchLog}, want: "log ci=fmt:deploy"},
		"always":         {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x","description":"d","when":"always"}]`}, want: "a"},
		"another file instead": {files: map[string]string{"monitors/monitors.json": watchLog, "conf/m.json": `[{"name":"b","command":"x","description":"d"}]`,
			".claude-plugin/plugin.json": `{"name":"fmt","experimental":{"monitors":"./conf/m.json"}}`}, want: "b"},
		"in the manifest":     {files: map[string]string{".claude-plugin/plugin.json": `{"name":"fmt","experimental":{"monitors":[{"name":"c","command":"x","description":"d"}]}}`}, want: "c"},
		"the older key":       {files: map[string]string{".claude-plugin/plugin.json": `{"name":"fmt","monitors":[{"name":"c","command":"x","description":"d"}]}`}, want: "c"},
		"an unknown key":      {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x","description":"d","restart":true},{"name":"b","command":"x","description":"d"}]`}, want: "b", problem: "restart"},
		"no description":      {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x"}]`}, problem: "description"},
		"no command":          {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":" ","description":"d"}]`}, problem: "command"},
		"another when":        {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x","description":"d","when":"hourly"}]`}, problem: "hourly"},
		"the same name twice": {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x","description":"d"},{"name":"a","command":"y","description":"d"}]`}, want: "a", problem: "twice"},
		"an option":           {files: map[string]string{"monitors/monitors.json": `[{"name":"a","command":"x ${user_config.key}","description":"d"}]`}, problem: "option"},
		"an object":           {files: map[string]string{"monitors/monitors.json": `{"monitors":[]}`}, problem: "list"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			g := install(t, s, write(t, t.TempDir(), with(map[string]string{".claude-plugin/plugin.json": `{"name":"fmt"}`, "skills/deploy/SKILL.md": "---\ndescription: d\n---\nx"}, c.files)))
			p, err := loaded(t, s, g.ID)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, m := range p.Monitors {
				if m.Skill != "" {
					m.Name += "=" + m.Skill
				}
				got = append(got, m.Name)
				if m.Vars["CLAUDE_PLUGIN_ROOT"] != p.Root || m.Vars["CLAUDE_PROJECT_DIR"] != "/proj" {
					t.Errorf("variables %v", m.Vars)
				}
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("got %v, want %q", got, c.want)
			}
			if all := strings.Join(p.Problems, "\n"); !strings.Contains(all, c.problem) || c.problem == "" && all != "" {
				t.Errorf("problems: %s", all)
			}
			if len(p.Unsupported) > 0 {
				t.Errorf("not supported: %v", p.Unsupported)
			}
		})
	}
}

// What is approved is what is shown: every monitor's command and every
// program that the agent's commands can find by name.
func TestReviewShowsMonitorsAndPrograms(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	g, err := s.Prepare(context.Background(), write(t, t.TempDir(), map[string]string{".claude-plugin/plugin.json": `{"name":"fmt"}`,
		"monitors/monitors.json": watchLog, "bin/deploy.sh": "#!/bin/sh\n", "bin/lib/inner.sh": "x"}), "")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Discard()
	text := strings.Join(g.Text(), "\n")
	for _, want := range []string{
		`monitor log, from the start of a conversation: runs tail -F "${CLAUDE_PROJECT_DIR}/app.log"`,
		`monitor ci, from the first use of /fmt:deploy: runs ${CLAUDE_PLUGIN_ROOT}/scripts/ci.sh`,
		"program for the agent's commands: deploy.sh", "outside any sandbox",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "commands: inner.sh") || strings.Contains(text, "Not supported") || strings.Contains(text, "starts nothing") {
		t.Error(text)
	}
}

// A plugin approved by an OnlyBash that said "not supported" waits for another
// look; one that has only hooks is not asked about again.
func TestProgramsNeedTheirOwnApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	hook := map[string]string{"hooks/hooks.json": sample["hooks/hooks.json"]}
	for name, c := range map[string]struct {
		files map[string]string
		asks  bool
		since int
	}{
		"monitor":  {with(hook, map[string]string{"monitors/monitors.json": watchLog}), true, 16},
		"program":  {map[string]string{"bin/deploy.sh": "x"}, true, 16},
		"the hook": {hook, false, hookKinds},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			g := install(t, s, write(t, t.TempDir(), with(c.files, map[string]string{".claude-plugin/plugin.json": `{"name":"fmt"}`})))
			if err := s.update(ctx, func(st *State) error {
				r := st.Plugins[g.ID]
				r.HookVersion = c.since
				st.Plugins[g.ID] = r
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			p, err := loaded(t, s, g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Monitors)+len(p.Programs) > 0 || strings.Contains(strings.Join(p.Problems, " "), "plugin update "+g.ID) != c.asks {
				t.Errorf("monitors %v, programs %v, problems %v", p.Monitors, p.Programs, p.Problems)
			}
			again, err := s.PrepareUpdate(ctx, g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if again.Unchanged == c.asks {
				t.Errorf("unchanged: %v", again.Unchanged)
			}
			if err := again.Commit(ctx, ""); err != nil {
				t.Fatal(err)
			}
			if p, err = loaded(t, s, g.ID); err != nil || c.asks && len(p.Monitors)+len(p.Programs) == 0 {
				t.Errorf("after the approval: %v, %+v", err, p)
			}
		})
	}
}

// A file that somebody puts beside the approved programs would be found by
// name like them.
func TestAddedProgramWithholdsThePlugin(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	g := install(t, s, write(t, t.TempDir(), map[string]string{".claude-plugin/plugin.json": `{"name":"fmt"}`, "bin/deploy.sh": "x"}))
	p, err := loaded(t, s, g.ID)
	if err != nil || !slices.Equal(p.Programs, []string{"deploy.sh"}) {
		t.Fatalf("%v, %+v", err, p)
	}
	added := filepath.Join(p.Root, "bin", "other")
	if err := os.WriteFile(added, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := loaded(t, s, g.ID); err == nil || !strings.Contains(err.Error(), "bin/other") {
		t.Errorf("a program was added: %v", err)
	}
	if st, _ := s.State(); s.Verify(st.Plugins[g.ID]) == nil {
		t.Error("Verify does not see it")
	}
}
