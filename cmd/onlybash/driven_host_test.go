package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// driver is a program that runs onlybash -p with stream-json both ways.
type driver struct {
	t    *testing.T
	in   *os.File
	out  syncBuffer
	errb syncBuffer
	read int
	code chan int
}

func drive(t *testing.T, args ...string) *driver {
	t.Helper()
	d := &driver{t: t, in: pipeStdin(t), code: make(chan int, 1)}
	go func() {
		d.code <- runCLI(append([]string{"-p", "--verbose", "--input-format", "stream-json", "--output-format", "stream-json"}, args...), &d.out, &d.errb)
	}()
	return d
}

func (d *driver) send(line string) { _, _ = io.WriteString(d.in, strings.TrimSuffix(line, "\n")+"\n") }

// next is the next line of this type, and of this subtype unless "".
func (d *driver) next(kind, subtype string) map[string]any {
	d.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for {
			line, _, whole := strings.Cut(d.out.String()[d.read:], "\n")
			if !whole {
				break
			}
			d.read += len(line) + 1
			var m map[string]any
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				d.t.Fatalf("%v in %q", err, line)
			}
			if m["type"] == kind && (subtype == "" || m["subtype"] == subtype) {
				return m
			}
		}
	}
	d.t.Fatalf("no line %s %s:\n%s\n%s", kind, subtype, d.out.String(), d.errb.String())
	return nil
}

func (d *driver) end() int {
	d.t.Helper()
	_ = d.in.Close()
	select {
	case code := <-d.code:
		return code
	case <-time.After(30 * time.Second):
		d.t.Fatalf("it goes on:\n%s\n%s", d.out.String(), d.errb.String())
		return -1
	}
}

func answerLine(id any, response string) string {
	return `{"type":"control_response","response":{"subtype":"success","request_id":"` + id.(string) + `","response":` + response + `}}`
}

func TestProgramAnswersPermission(t *testing.T) {
	for _, c := range []struct {
		name, answer string // "" ends the input instead, "wait" says nothing
		allowed      bool
		told         string // what the model reads
	}{
		{"allow", `{"behavior":"allow"}`, true, ""},
		{"allow the same input", `{"behavior":"allow","updatedInput":SAME}`, true, ""},
		{"allow another input", `{"behavior":"allow","updatedInput":{"command":"touch other"}}`, false, "as it is or not at all"},
		{"deny", `{"behavior":"deny","message":"not on a Friday"}`, false, "not on a Friday"},
		{"deny without a word", `{"behavior":"deny"}`, false, "refused this"},
		{"neither", `{"behaviour":"allow"}`, false, "neither allow nor deny"},
		{"no answer to read", `"allow"`, false, "could not be read"},
		{"input ends", "", false, "has closed its input"},
		{"silence", "wait", false, "did not answer within 300ms"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.ToSlash(t.TempDir())
			script := model.NewScript(
				model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "touch '" + dir + "/made'"})}},
				model.ScriptStep{Text: "done"},
			)
			_, url, sid := goalFlowServer(t, script)
			t.Chdir(t.TempDir())
			if c.answer == "wait" {
				t.Setenv("ONLYBASH_PERMISSION_PROMPT_TIMEOUT_MS", "300")
			}
			d := drive(t, "--server", url, "--resume", sid, "--permission-mode", "manual", "--permission-prompts", "host")
			d.send(userLine("go"))
			ask := d.next("control_request", "")
			request, _ := ask["request"].(map[string]any)
			input, _ := request["input"].(map[string]any)
			if request["subtype"] != "can_use_tool" || request["tool_name"] != "bash" || input["command"] != "touch '"+dir+"/made'" || request["tool_use_id"] == "" {
				t.Fatalf("%v", ask)
			}
			switch c.answer {
			case "":
				_ = d.in.Close()
			case "wait":
			default:
				same, _ := json.Marshal(input)
				d.send(answerLine(ask["request_id"], strings.Replace(c.answer, "SAME", string(same), 1)))
			}
			used := d.next("user", "")
			said, _ := json.Marshal(used)
			_, err := os.Stat(dir + "/made")
			if c.allowed != (err == nil) || !strings.Contains(string(said), c.told) {
				t.Errorf("ran: %v; the model reads %s", err == nil, said)
			}
			last := d.next("result", "")
			if denied, _ := last["permission_denials"].([]any); (len(denied) == 0) != c.allowed || last["is_error"] != false {
				t.Errorf("%v", last)
			}
			if code := d.end(); code != 0 {
				t.Errorf("exit %d: %s", code, d.errb.String())
			}
		})
	}
}

// Without the flag nobody is asked: a program that does not know of the
// questions would leave them open.
func TestProgramIsAskedOnlyWithTheFlag(t *testing.T) {
	_, url, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "touch made"})}},
		model.ScriptStep{Text: "done"},
	))
	t.Chdir(t.TempDir())
	d := drive(t, "--server", url, "--resume", sid, "--permission-mode", "manual")
	d.send(userLine("go"))
	d.next("system", "permission_denied")
	d.next("result", "success")
	if code := d.end(); code != 0 || strings.Contains(d.out.String(), "control_request") {
		t.Errorf("exit %d: %s", code, d.out.String())
	}
}

func TestProgramAnswersAQuestion(t *testing.T) {
	question := map[string]any{"questions": []any{map[string]any{"question": "Which colour?", "header": "Colour", "multiSelect": true,
		"options": []any{map[string]any{"label": "Red", "description": "warm"}, map[string]any{"label": "Blue", "description": "cold"}}}}}
	for answer, told := range map[string]string{
		`{"behavior":"allow","updatedInput":{"answers":{"Which colour?":["Red","Blue"]}}}`: "Red, Blue",
		`{"behavior":"allow"}`:                 "declined to answer",
		`{"behavior":"deny","message":"busy"}`: "declined to answer",
	} {
		_, url, sid := goalFlowServer(t, model.NewScript(
			model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("ask_user_question", question)}},
			model.ScriptStep{Text: "done"},
		))
		t.Chdir(t.TempDir())
		d := drive(t, "--server", url, "--resume", sid, "--permission-prompts", "host")
		d.send(userLine("go"))
		ask := d.next("control_request", "")
		if r, _ := ask["request"].(map[string]any); r["tool_name"] != "ask_user_question" {
			t.Fatalf("%v", ask)
		}
		d.send(answerLine(ask["request_id"], answer))
		if said, _ := json.Marshal(d.next("user", "")); !strings.Contains(string(said), told) {
			t.Errorf("%s: the model reads %s", answer, said)
		}
		d.next("result", "success")
		if code := d.end(); code != 0 {
			t.Errorf("exit %d: %s", code, d.errb.String())
		}
	}
}

func TestProgramInterrupts(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	_, url, sid := goalFlowServer(t, model.NewScript(
		model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "touch '" + dir + "/began'; for i in $(seq 300); do [ -e '" + dir + "/stopped' ] && break; sleep 0.1; done; touch '" + dir + "/after'"})}},
		model.ScriptStep{Text: "two"},
	))
	t.Chdir(t.TempDir())
	d := drive(t, "--server", url, "--resume", sid, "--permission-mode", "bypassPermissions")
	d.send(`{"type":"control_request","request_id":"r0","request":{"subtype":"interrupt"}}`) // nothing runs
	d.next("control_response", "")
	d.send(userLine("one"))
	d.send(`{"type":"user","uuid":"u-2","message":{"role":"user","content":"two"}}`)
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(dir + "/began"); err == nil {
			break
		}
	}
	d.send(`{"type":"control_request","request_id":"r1","request":{"subtype":"dance"}}`)
	d.send(`{"type":"control_request","request_id":"r2","request":{"subtype":"interrupt"}}`)
	var results []map[string]any
	answers := map[string]map[string]any{}
	for len(results) < 2 || len(answers) < 2 {
		news := d.out.String()[d.read:]
		news = news[:strings.LastIndex(news, "\n")+1]
		d.read += len(news)
		for _, l := range drivenLines(t, news) {
			switch l["type"] {
			case "result":
				results = append(results, l)
			case "control_response":
				r := l["response"].(map[string]any)
				answers[r["request_id"].(string)] = r
			}
		}
		if t.Failed() {
			t.FailNow()
		}
		time.Sleep(50 * time.Millisecond)
	}
	waiting, _ := json.Marshal(answers["r2"]["response"])
	if answers["r1"]["subtype"] != "error" || answers["r2"]["subtype"] != "success" || string(waiting) != `{"still_queued":["u-2"]}` {
		t.Errorf("answers %v", answers)
	}
	if results[0]["is_error"] != true || results[0]["terminal_reason"] != "aborted_tools" || results[1]["result"] != "two" {
		t.Errorf("results %v", results)
	}
	if code := d.end(); code != 1 {
		t.Errorf("exit %d", code)
	}
	_ = os.WriteFile(dir+"/stopped", nil, 0o600)
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(dir + "/after"); err == nil {
		t.Error("the command went on")
	}
}
