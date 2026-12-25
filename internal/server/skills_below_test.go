package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card P28: the skills of a folder below the start folder are there from the
// first use of a file in it to the end of the conversation, in a repository
// that the person trusts.
func TestSkillsOfFoldersBelow(t *testing.T) {
	call := func(name, args string) model.FakeTurn {
		return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c1", Name: name, Arguments: args}}}
	}
	read, done := bashTurn("cat apps/web/src/a.ts"), model.FakeTurn{Text: "done"}
	h := newHookHarness(t, []model.FakeTurn{
		read, done, // not trusted
		read, call("skill", `{"name":"apps/web:deploy"}`), call("skill", `{"name":"lint"}`), read, done,
		done,       // typed by the person
		read, done, // deploy is switched off
	})
	skill := func(dir, name, text string) {
		h.write(filepath.Join(h.project, filepath.FromSlash(dir), ".claude", "skills", name, "SKILL.md"), "---\ndescription: d of "+text+"\n---\n"+text)
	}
	skill("", "deploy", "ROOT")
	skill("apps/web", "deploy", "WEB")
	skill("apps/web", "lint", "LINT")
	skill("apps/api", "serve", "API")
	skill("apps/web/node_modules/x", "bad", "OTHERS")
	h.write(filepath.Join(h.project, "apps", "web", "src", "a.ts"), "let a = 1\n")
	last := func(back int) string {
		reqs := h.fake.Requests()
		msgs := reqs[len(reqs)-back].Messages
		return msgs[len(msgs)-1].Content
	}

	first := h.turn("", "go", nil)
	if strings.Contains(last(1), "lint") {
		t.Errorf("from a repository that is not trusted: %s", last(1))
	}
	trustRepository(t, h.project)
	task := h.turn("", "go", nil)
	if first.SessionID == task.SessionID {
		t.Fatal("one conversation")
	}
	named := last(4)
	for _, want := range []string{"project_skills", "- apps/web:deploy: d of WEB [for files in apps/web/]", "- lint: d of LINT"} {
		if !strings.Contains(named, want) {
			t.Errorf("no %q in %s", want, named)
		}
	}
	if strings.Contains(named, "serve") || strings.Contains(named, "OTHERS") {
		t.Errorf("of other folders: %s", named)
	}
	if !strings.Contains(last(3), "WEB") || !strings.Contains(last(2), "LINT") || strings.Contains(last(1), "project_skills") {
		t.Errorf("loaded: %s\n%s\n%s", last(3), last(2), last(1))
	}
	reqs := h.fake.Requests()
	list := func(i int) string {
		for _, tool := range reqs[i].Tools {
			if tool.Name == "skill" {
				return tool.Description
			}
		}
		return ""
	}
	if now := list(len(reqs) - 1); strings.Contains(now, "lint") || now != list(2) {
		t.Errorf("the list of the tool changed: %s", now)
	}

	// The conversation keeps them, for the menu and for the person.
	sess, err := h.srv.Store.GetSession(context.Background(), task.SessionID)
	if err != nil || len(sess.SkillFolders) != 1 {
		t.Fatal(sess, err)
	}
	offered := func(session string) bool {
		rec := httptest.NewRecorder()
		h.srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/skills?project_dir="+url.QueryEscape(h.project)+"&session_id="+session, nil))
		var out api.SkillList
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		_, ok := skills.Find(out.Skills, "apps/web:deploy")
		return ok
	}
	if !offered(task.SessionID) || offered(first.SessionID) || offered("") {
		t.Error("offered in another conversation, or not in this one")
	}
	h.turn(task.SessionID, "/apps/web:deploy now", nil)
	if !strings.Contains(last(1), "WEB") {
		t.Errorf("typed: %s", last(1))
	}

	// What is switched off by its plain name is off.
	h.write(filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json"), `{"skillOverrides":{"deploy":"off"}}`)
	h.turn("", "go", nil)
	if strings.Contains(last(1), "deploy") || !strings.Contains(last(1), "lint") {
		t.Errorf("switched off: %s", last(1))
	}
}
