package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
)

// --setting-sources without "project" leaves out the project's skills,
// commands and workflows, and without "user" the person's (card #478), in a
// run and in the client's lists. "local" has only a settings file.
func TestSettingSourcesSkills(t *testing.T) {
	h := newHookHarness(t, repeatTurns(3, "true"))
	const body = "---\ndescription: d\n---\nx"
	const flow = "export const meta = { name: 'NAME', description: 'd' }\nreturn 1\n"
	ours := filepath.Join(h.project, ".claude")
	h.write(filepath.Join(ours, "skills", "repo-skill", "SKILL.md"), body)
	h.write(filepath.Join(ours, "skills", "both", "SKILL.md"), body+" PROJECT")
	h.write(filepath.Join(ours, "commands", "repo-command.md"), body)
	h.write(filepath.Join(ours, "workflows", "repo-flow.js"), strings.Replace(flow, "NAME", "repo-flow", 1))
	h.write(filepath.Join(h.project, "part", ".claude", "skills", "part-skill", "SKILL.md"), body)
	h.write(filepath.Join(ours, "agents", "repo-agent.md"), "---\nname: repo-agent\ndescription: d\n---\nx")
	h.write(filepath.Join(config.Home(), "skills", "my-skill", "SKILL.md"), body)
	h.write(filepath.Join(config.Home(), "skills", "both", "SKILL.md"), body+" MINE")
	h.write(filepath.Join(config.Home(), "workflows", "my-flow.js"), strings.Replace(flow, "NAME", "my-flow", 1))
	trustRepository(t, h.project)

	project := []string{"part-skill", "repo-agent", "repo-command", "repo-flow", "repo-skill"}
	mine := []string{"my-flow", "my-skill"}
	session := h.turn("", "hello", nil).SessionID
	s, err := h.srv.Store.GetSession(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(h.project)
	s.SkillFolders = []string{filepath.Join(real, "part")}
	if err := h.srv.Store.UpdateSession(context.Background(), s, s.Version); err != nil {
		t.Fatal(err)
	}
	for sources, want := range map[string][]string{
		"": append(slices.Clone(mine), project...), "user,project,local": append(slices.Clone(mine), project...),
		"user": mine, "user, local": mine, "project": project, "local": nil, ",": nil,
	} {
		slices.Sort(want)
		check := func(where string, got []string) {
			t.Helper()
			got = slices.DeleteFunc(got, func(n string) bool { return !slices.Contains(append(slices.Clone(mine), project...), n) })
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s with sources %q: %v, want %v", where, sources, got, want)
			}
		}
		var names []string
		for _, path := range []string{"/v1/skills", "/v1/agent-definitions"} {
			rec := httptest.NewRecorder()
			q := url.Values{"project_dir": {h.project}, "session_id": {session}, "setting_sources": {sources}}
			h.srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", path+"?"+q.Encode(), nil))
			var got struct{ Skills, Definitions []struct{ Name string } }
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			for _, x := range append(got.Skills, got.Definitions...) {
				names = append(names, x.Name)
			}
		}
		check("the lists", names)

		md := map[string]string{ProjectDirKey: h.project, "setting_sources": sources}
		found, _, _, _ := h.srv.ext.forRun(context.Background(), h.project, md)
		names = nil
		for _, sk := range found {
			names = append(names, sk.Name)
		}
		if b := h.srv.ext.skillsBelow(h.project, sources, found, nil, s.SkillFolders); b != nil {
			names = append(names, b.all[0].Name)
		}
		if slices.Contains(want, "repo-agent") {
			names = append(names, "repo-agent")
		}
		check("a run", names)
		for _, w := range h.srv.ext.runWorkflows(context.Background(), h.project, md, config.Switches{Workflows: true}) {
			if !slices.Contains(want, w.Name) && !w.Bundled {
				t.Errorf("sources %q: the workflow %s can be run", sources, w.Name)
			}
		}
		// The person's own is not hidden by one that does not count.
		if both, _ := skills.Find(found, "both"); sources == "user" && both.Scope != skills.ScopeUser || sources == "project" && both.Scope != skills.ScopeProject {
			t.Errorf("sources %q: both is from %q", sources, both.Scope)
		}
	}
}
