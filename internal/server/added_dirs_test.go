package server

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/skills"
)

// Card #466: a folder named with --add-dir brings its skills, commands and
// agents from the next turn on, and what they may do needs the person's yes
// for that folder.
func TestAddedFolders(t *testing.T) {
	h := newHookHarness(t, repeatTurns(20, "true"))
	other, log := filepath.Join(t.TempDir(), "cli"), filepath.Join(t.TempDir(), "log")
	in := func(name string) string { return filepath.Join(other, ".claude", filepath.FromSlash(name)) }
	h.write(filepath.Join(h.project, ".claude", "skills", "verify", "SKILL.md"), "---\ndescription: d\n---\nOURS")
	h.write(in("skills/verify/SKILL.md"), "---\ndescription: d\n---\nTHEIRS")
	h.write(in("commands/ran.md"), "---\nallowed-tools: Bash\n---\nx !`echo INJECT-$((40+2))`")
	h.write(in("skills/guard/SKILL.md"), "---\ndescription: d\nhooks:\n"+fileHook("PreToolUse", "sh '"+filepath.ToSlash(other)+"/h.sh'", "")+"---\nBe careful.")
	h.write(filepath.Join(other, "h.sh"), "echo pre >> '"+log+"'")
	h.write(in("agents/rev.md"), "---\nname: rev\ndescription: d\n---\nx")
	h.write(in("settings.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo settings >> '`+log+`'"}]}]}}`)
	md := map[string]string{addDirsKey: other}
	prompt := func() string {
		reqs := h.fake.Requests()
		for i := len(reqs) - 1; i >= 0; i-- {
			for _, m := range slices.Backward(reqs[i].Messages) {
				if strings.Contains(m.Content, "THEIRS") || strings.Contains(m.Content, "INJECT-42") || strings.Contains(m.Content, "CHANGED") {
					return m.Content
				}
			}
		}
		return ""
	}

	// The lists of the client.
	list := func(path, query string) string {
		rec := httptest.NewRecorder()
		h.srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", path+"?project_dir="+url.QueryEscape(h.project)+query, nil))
		return rec.Body.String()
	}
	named := "&add_dir=" + url.QueryEscape(other)
	var got struct{ Skills []skills.Skill }
	if err := json.Unmarshal([]byte(list("/v1/skills", named)), &got); err != nil {
		t.Fatal(err)
	}
	if s, ok := skills.Find(got.Skills, "cli:verify"); !ok || s.Added != other {
		t.Errorf("cli:verify: %+v", s)
	}
	if s, _ := skills.Find(got.Skills, "verify"); s.Added != "" {
		t.Errorf("verify: %+v", s)
	}
	if a := list("/v1/agent-definitions", named); !strings.Contains(a, `"rev"`) || !strings.Contains(a, `"added"`) {
		t.Errorf("agents: %s", a)
	}
	// One that only a settings file names brings nothing.
	h.write(h.shared(), `{"permissions":{"additionalDirectories":["`+filepath.ToSlash(other)+`"]}}`)
	if a := list("/v1/agent-definitions", "") + list("/v1/skills", ""); strings.Contains(a, `"rev"`) || strings.Contains(a, "guard") {
		t.Errorf("named by the settings only: %s", a)
	}

	id := h.turn("", "/cli:verify", md).SessionID
	if !strings.Contains(prompt(), "THEIRS") {
		t.Error("the skill was not loaded")
	}
	h.write(in("skills/verify/SKILL.md"), "---\ndescription: d\n---\nCHANGED")
	h.turn(id, "/cli:verify", md)
	if !strings.Contains(prompt(), "CHANGED") {
		t.Error("a change during the conversation does not count")
	}

	// Trust in the project is not trust in the other folder.
	trustRepository(t, h.project)
	if task := h.turn("", "/ran", md); !strings.Contains(task.Error, "not said you trust") {
		t.Errorf("not trusted: %s %q", task.State, task.Error)
	}
	task := h.turn("", "/guard", md)
	held := parentEvents(t, h.srv, task.ID, "hooks.withheld")
	if len(held) != 1 || !strings.Contains(held[0].Data["how"].(string), "cd ") || !strings.Contains(held[0].Data["how"].(string), "hooks approve") {
		t.Fatalf("%+v", held)
	}
	decide(t, other, "guard")
	task = h.turn("", "/guard", md)
	if held = parentEvents(t, h.srv, task.ID, "hooks.withheld"); len(held) != 1 || !strings.HasPrefix(held[0].Data["how"].(string), "onlybash trust ") {
		t.Fatalf("approved, not trusted: %+v", held)
	}
	if data, _ := os.ReadFile(log); len(data) != 0 {
		t.Errorf("a hook ran: %s", data)
	}
	trustRepository(t, other)
	h.turn("", "/ran", md)
	if !strings.Contains(prompt(), "INJECT-42") {
		t.Error("the command of a trusted folder did not run")
	}
	h.turn("", "/guard", md)
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), "pre") || strings.Contains(string(data), "settings") {
		t.Errorf("hooks: %s", data)
	}
	h.write(filepath.Join(other, "h.sh"), "echo other >> '"+log+"'") // not what was approved
	h.turn("", "/guard", md)
	if data, _ := os.ReadFile(log); strings.Contains(string(data), "other") {
		t.Error("a changed script ran")
	}

	// Without the project's files it brings none.
	x := h.srv.ext
	for from, want := range map[string]int{"": 1, "user, project": 1, "user": 0} {
		if n := len(x.added(h.project, map[string]string{addDirsKey: other + "\n" + h.project + "\n" + other, "setting_sources": from})); n != want {
			t.Errorf("sources %q: %d folders", from, n)
		}
	}
}
