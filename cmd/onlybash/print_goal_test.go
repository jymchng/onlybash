package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// onlybash -p "/goal CONDITION" works until a check says that it is met, and
// has one answer.
func TestGoalAsThePromptOfPrint(t *testing.T) {
	var fake *model.Fake
	on := func(turns []string, args ...string) (int, string, string) {
		script := make([]model.FakeTurn, len(turns))
		for i := range turns {
			script[i].Text = turns[i]
		}
		fake = model.NewFake(script)
		_, url, _ := goalFlowServer(t, fake)
		return run(append([]string{"--server", url, "--provider", "fake", "--model", "fake-1"}, args...)...)
	}
	const missing, met = `{"met":false,"reason":"no test ran"}`, `{"met":true,"reason":"they pass"}`

	if code, out, errOut := on([]string{"first", missing, "second", met}, "-p", "/goal the tests pass"); code != exitOK || out != "second\n" || strings.Contains(errOut, "oal") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	if first := fake.Requests()[0]; !strings.Contains(first.Messages[len(first.Messages)-1].Content, "Work toward this goal and stop when it is met: the tests pass") {
		t.Errorf("%+v", first.Messages)
	}
	if code, out, errOut := on([]string{"first", missing, "second", met}, "-p", "--verbose", "/goal the tests pass"); code != exitOK || out != "second\n" ||
		!strings.Contains(errOut, "Goal not met yet: no test ran") || !strings.Contains(errOut, "2 turns") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	// Who runs it unattended reads that the goal was not reached.
	if code, out, errOut := on([]string{"first", `{"met":false,"impossible":true,"reason":"there are no tests"}`}, "-p", "/goal the tests pass"); code != exitOK || out != "first\n" ||
		!strings.Contains(errOut, "Goal cannot be met") || !strings.Contains(errOut, "there are no tests") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	t.Setenv("ONLYBASH_STOP_HOOK_BLOCK_CAP", "0")
	if code, out, errOut := on([]string{"only talk", missing}, "-p", "/goal the tests pass"); code != exitOK || out != "only talk\n" ||
		!strings.Contains(errOut, "Goal not met: no tool was used") || !strings.Contains(errOut, "no test ran") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	t.Setenv("ONLYBASH_STOP_HOOK_BLOCK_CAP", "8")

	code, out, _ := on([]string{"first", missing, "second", met}, "-p", "--output-format", "stream-json", "--verbose", "/goal the tests pass")
	var said []string
	results := 0
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		var line struct {
			Type, Result string
			NumTurns     int `json:"num_turns"`
			Message      struct {
				Content []struct{ Text string }
			}
		}
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatal(err)
		}
		if line.Type == "result" {
			if results++; line.Result != "second" || line.NumTurns != 2 {
				t.Errorf("%s", l)
			}
		}
		for _, c := range line.Message.Content {
			said = append(said, line.Type+": "+c.Text)
		}
	}
	want := []string{"assistant: Goal set: the tests pass", "assistant: first", "user: Stop hook feedback:\n[the tests pass]: no test ran", "assistant: second"}
	if code != exitOK || results != 1 || strings.Join(said, "|") != strings.Join(want, "|") {
		t.Errorf("%d, %d results: %q", code, results, said)
	}

	if code, out, _ := on(nil, "-p", "/goal"); code != exitOK || !strings.Contains(out, "No goal set. Usage: /goal <condition>") {
		t.Errorf("%d %q", code, out)
	}
	if code, _, errOut := on(nil, "-p", "/goal "+strings.Repeat("x", 8001)); code == exitOK || !strings.Contains(errOut, "8000 characters") {
		t.Errorf("%d %q", code, errOut)
	}
}

// A goal may name a skill: the model loads it, and the check reads the goal as typed.
func TestGoalThatNamesASkill(t *testing.T) {
	fake := model.NewFake([]model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "skill", Arguments: `{"name":"board","args":"BOARD.md"}`}}},
		{Text: "stage one is done"}, {Text: `{"met":true,"reason":"done"}`},
	})
	_, url, _ := goalFlowServer(t, fake)
	dir := filepath.Join(os.Getenv("HOME"), ".onlybash", "skills", "board")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: board\ndescription: Works on a board\n---\nStage one: count the cards of $ARGUMENTS.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run("--server", url, "--provider", "fake", "--model", "fake-1", "-p", "/goal /board BOARD.md")
	if code != exitOK || out != "stage one is done\n" {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	last := func(i int) string { m := fake.Requests()[i].Messages; return m[len(m)-1].Content }
	if got := last(1); !strings.Contains(got, "Stage one: count the cards of BOARD.md.") {
		t.Errorf("the model read %q", got)
	}
	if got := last(2); !strings.Contains(got, "Goal: /board BOARD.md\n") {
		t.Errorf("the check read %q", got)
	}
}
