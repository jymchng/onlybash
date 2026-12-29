package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #506: what other programs read is a contract (docs/programs.md). These
// files show each change of it in review: go test ./cmd/onlybash -run
// TestContract -update. A field that is gone or has another type belongs in
// the changelog, under "What scripts will notice".

// The tests run in other folders.
var contractDir, _ = os.Getwd()

func checkContract(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(contractDir, "testdata", "contract", name)
	if !*updateInventory {
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.ReplaceAll(string(want), "\r\n", "\n"); got != want {
			t.Errorf("%s: programs read something else now (docs/programs.md says what may change).\n--- got\n%s\n--- want\n%s", name, got, want)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shape lists the fields of v and their types.
func shape(v any, path string, out map[string]string) {
	kind := ""
	switch v := v.(type) {
	case map[string]any:
		if kind = "object"; len(v) > 0 && !strings.HasSuffix(path, ".metadata") && path != "[].data" {
			kind = ""
		}
		for k, x := range v {
			if kind != "" {
				break // a client's own keys, or an event's (docs/api.md)
			}
			shape(x, path+"."+k, out)
		}
	case []any:
		if len(v) == 0 {
			kind = "list"
		}
		for _, x := range v {
			shape(x, path+"[]", out)
		}
	case string:
		kind = "text"
	case float64:
		kind = "number"
	case bool:
		kind = "true or false"
	case nil:
		kind = "null"
	}
	if kind != "" && !strings.Contains(out[path], kind) {
		out[path] = strings.TrimPrefix(out[path]+", "+kind, ", ")
	}
}

func shapeLines(v any) string {
	fields := map[string]string{}
	shape(v, "", fields)
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		fmt.Fprintf(&b, "  %-40s %s\n", k, fields[k])
	}
	return b.String()
}

func TestContractOfCommands(t *testing.T) {
	c, url, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "true"})}},
		model.ScriptStep{Text: "done"},
	))
	t.Chdir(t.TempDir())
	if code, _, errb := run("-p", "--server", url, "--resume", sid, "hi"); code != 0 {
		t.Fatal(errb)
	}
	tasks, err := c.ListTasks(t.Context(), map[string]string{"session_id": sid})
	if err != nil || len(tasks) != 1 {
		t.Fatal(tasks, err)
	}
	var b strings.Builder
	for _, args := range []string{
		"agents --json",
		"agent list --json",
		"agent get agt_g --json",
		"auth status",
		"cleanup --dry-run --json",
		"goal-max list --json",
		"hooks list --json",
		"plugin list --json",
		"run --json --agent agt_g hi",
		"session list --json",
		"session get SESSION --json",
		"task list --json",
		"task get TASK --json",
		"task result TASK --json",
		"task watch TASK --json",
		"usage --json",
	} {
		words := strings.Fields(strings.NewReplacer("SESSION", sid, "TASK", tasks[0].ID).Replace(args))
		if words[0] != "auth" && words[0] != "hooks" && words[0] != "plugin" {
			words = append([]string{"--server", url}, words...)
		}
		code, out, errb := run(words...)
		fmt.Fprintf(&b, "onlybash %s (exit code %d)\n", args, code)
		dec, n := json.NewDecoder(strings.NewReader(out)), 0
		var all []any
		for ; dec.More(); n++ {
			var v any
			if err := dec.Decode(&v); err != nil {
				t.Errorf("%s: %v in %.300q; %s", args, err, out, errb)
				break
			}
			all = append(all, v)
		}
		if n == 0 {
			t.Errorf("%s prints no JSON: %s", args, errb)
		} else if n == 1 {
			b.WriteString(shapeLines(all[0]))
		} else {
			b.WriteString("  a JSON value per line:\n" + shapeLines(all))
		}
	}
	checkContract(t, "commands.golden", b.String())
}

// contractLines are the lines of a run without what differs each time. Of the
// first, which lists what is there, only the fields.
func contractLines(t *testing.T, out string) string {
	ids := regexp.MustCompile(`\b(ses|tsk|apr|evt|agt)_[a-z0-9]+`)
	times := regexp.MustCompile(`"(duration_ms|duration_api_ms|ttft_ms)":\d+`)
	uuids := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	var b strings.Builder
	for _, l := range drivenLines(t, out) {
		if l["subtype"] == "init" {
			b.WriteString("system init:\n" + shapeLines(l))
			continue
		}
		var line bytes.Buffer
		enc := json.NewEncoder(&line)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(l)
		text := uuids.ReplaceAllString(line.String(), "UUID")
		text = ids.ReplaceAllString(text, "${1}_1")
		b.WriteString(times.ReplaceAllString(text, `"$1":0`))
	}
	return b.String()
}

// One conversation with everything a program can be told and asked. The lines
// of each way a run can end are in internal/tui/testdata/print_lines.
func TestContractOfAProgram(t *testing.T) {
	question := map[string]any{"questions": []any{map[string]any{"question": "Which colour?", "header": "Colour", "multiSelect": false,
		"options": []any{map[string]any{"label": "Red", "description": "warm"}, map[string]any{"label": "Blue", "description": "cold"}}}}}
	_, url, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "mkdir one"})}},
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "mkdir two"})}},
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("ask_user_question", question)}},
		model.ScriptStep{Text: "done"},
	))
	t.Chdir(t.TempDir())
	d := drive(t, "--server", url, "--resume", sid, "--permission-mode", "manual", "--permission-prompts", "host",
		"--replay-user-messages", "--include-partial-messages")
	d.send(`{"type":"user","uuid":"11111111-1111-4111-8111-111111111111","message":{"role":"user","content":[{"type":"text","text":"go"}]}}`)
	for _, answer := range []string{
		`{"behavior":"allow"}`,
		`{"behavior":"deny","message":"one is enough"}`,
		`{"behavior":"allow","updatedInput":{"answers":{"Which colour?":"Red"}}}`,
	} {
		d.send(answerLine(d.next("control_request", "")["request_id"], answer))
	}
	d.next("result", "")
	d.send(`{"type":"control_request","request_id":"r1","request":{"subtype":"interrupt"}}`)
	d.next("control_response", "")
	d.send(`{"type":"control_request","request_id":"r2","request":{"subtype":"of_tomorrow"}}`)
	d.next("control_response", "")
	d.send(userLine(""))
	d.next("result", "")
	d.send("{")
	d.next("result", "")
	if code := d.end(); code != 1 {
		t.Errorf("exit %d", code)
	}
	checkContract(t, "program.golden", contractLines(t, d.out.String()))
}
