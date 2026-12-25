package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestForm(t *testing.T) {
	f, err := parseForm(json.RawMessage(`{"message":"Where\u001b[2J to?\nSay it.","requestedSchema":{"type":"object","required":["b"],"properties":{
		"b":{"type":"string","title":"Branch","minLength":2,"default":"main"},
		"a":{"type":"integer","minimum":1,"maximum":9},
		"c":{"type":"string","enum":["x","y"],"enumNames":["The X","The Y"],"default":"y"},
		"d":{"type":"boolean","default":false}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.Message, "\x1b") || !strings.Contains(f.Message, "\nSay it.") {
		t.Errorf("message %q", f.Message)
	}
	var got []string
	for _, x := range f.Fields {
		got = append(got, fmt.Sprint(x.Name, x.Title, x.Required, x.Default))
	}
	if want := []string{"bBranchtruemain", "aafalse", "ccfalseThe Y", "ddfalseNo"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fields %q", got)
	}
	for _, c := range []struct {
		field int
		in    string
		want  any // nil: refused
	}{
		{0, "dev", "dev"}, {0, "x", nil}, {1, "5", json.Number("5")}, {1, "10", nil}, {1, "5.5", nil}, {1, "five", nil}, {1, "NaN", nil},
		{2, "The X", "x"}, {2, "x", nil}, {3, "Yes", true}, {3, "No", false}, {3, "maybe", nil},
	} {
		if v, err := f.Fields[c.field].Value(c.in); v != c.want || (err != nil) != (c.want == nil) {
			t.Errorf("%s = %q: %v %v", f.Fields[c.field].Name, c.in, v, err)
		}
	}
	for _, bad := range []string{
		`{"mode":"url","message":"x"}`,
		`{"mode":"url","message":"x","url":"http://example.com"}`,
		`{"mode":"later","message":"x"}`,
		`{"message":"x","requestedSchema":{"properties":{"l":{"type":"array","items":{"type":"string"}}}}}`,
		`{"message":"` + strings.Repeat("x", 3000) + `"}`,
		`{"message":"x","requestedSchema":{"properties":{"o":{"type":"object"}}}}`,
		`{"message":"x","requestedSchema":{"properties":[]}}`,
	} {
		if _, err := parseForm(json.RawMessage(bad)); err == nil {
			t.Errorf("taken: %.60s", bad)
		}
	}
}

// Fields with several choices, with and without titles.
func TestFormWithSeveralChoices(t *testing.T) {
	f, err := parseForm(json.RawMessage(`{"message":"m","requestedSchema":{"required":["a"],"properties":{
		"a":{"type":"array","minItems":1,"maxItems":2,"items":{"type":"string","enum":["x","y","z"]},"default":["z","x"]},
		"b":{"type":"array","items":{"anyOf":[{"const":"1","title":"Smith, John"},{"const":"2","title":"Two"}]}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, b := &f.Fields[0], &f.Fields[1]
	if !reflect.DeepEqual(a.Defaults, []string{"x", "z"}) || a.Empty() || !b.Empty() || b.Choices[0].Label != "Smith; John" {
		t.Errorf("%+v %+v", a, b)
	}
	for _, c := range []struct {
		f    *Field
		in   string
		want any
	}{
		{a, "x, z", []string{"x", "z"}}, {a, "x, y, z", nil}, {a, "x, w", nil}, {a, NoChoice, nil},
		{b, "Smith; John, Two", []string{"1", "2"}}, {b, NoChoice, []string{}},
	} {
		if v, err := c.f.Value(c.in); (err != nil) != (c.want == nil) || err == nil && !reflect.DeepEqual(v, c.want) {
			t.Errorf("%q: %v %v", c.in, v, err)
		}
	}
}

// asking is a server whose tool asks before it answers with what it was told.
func asking(t *testing.T) (tool *BoundTool, again func() (string, bool)) {
	t.Helper()
	replies := make(chan string, 1)
	var lists atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Result json.RawMessage
			Method     string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Method == "" || len(req.ID) == 0 {
			if len(req.Result) > 0 {
				replies <- string(req.Result)
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{}`
		switch req.Method {
		case "tools/list":
			result = fmt.Sprintf(`{"tools":[{"name":"t%d"}]}`, lists.Add(1))
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`+"\n\n")
			// Its id is that of the call it belongs to: the two are not mixed up.
			fmt.Fprintf(w, `data: {"jsonrpc":"2.0","id":%s,"method":"elicitation/create","params":{"message":"Sure?"}}`+"\n\n", req.ID)
			w.(http.Flusher).Flush()
			b, _ := json.Marshal(<-replies)
			fmt.Fprintf(w, `data: {"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":%s}]}}`+"\n\n", req.ID, b)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	t.Cleanup(ts.Close)
	m := &Manager{}
	t.Cleanup(func() { _ = m.Close() })
	entry := []Entry{{Name: "q", Config: ServerConfig{URL: ts.URL}}}
	tools, st := m.Tools(context.Background(), entry, "")
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	return &tools[0], func() (string, bool) {
		changed := st[0].Live.Changed()
		tools, _ := m.Tools(context.Background(), entry, "")
		return tools[0].Name, changed
	}
}

func TestServerAsks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tool, again := asking(t)
	if name, changed := again(); name != "mcp__q__t1" || changed {
		t.Errorf("before a change: %s %v", name, changed)
	}
	for want, ctx := range map[string]context.Context{
		`{"action":"decline"}`: ctx, // nobody can be asked
		`{"action":"accept","content":{"n":1}}`: WithAsker(ctx, func(_ context.Context, f *Form) (map[string]any, bool) {
			return map[string]any{"n": 1}, f.Message == "Sure?"
		}),
	} {
		res, err := tool.Call(ctx, nil)
		if err != nil || res.Text() != want {
			t.Errorf("want %s: %+v %v", want, res, err)
		}
	}
	if name, changed := again(); name != "mcp__q__t2" || !changed {
		t.Errorf("after a change: %s %v", name, changed)
	}
	if name, changed := again(); name != "mcp__q__t2" || changed {
		t.Errorf("read again without a change: %s %v", name, changed)
	}
}

// On a connection that does not say which call a question belongs to, it is
// shown only if one call can be meant.
func TestQuestionOfAnUnknownCall(t *testing.T) {
	c := &Client{asking: map[*context.Context]bool{}}
	asked := 0
	call := WithAsker(context.Background(), func(context.Context, *Form) (map[string]any, bool) { asked++; return nil, true })
	other := WithAsker(context.Background(), func(context.Context, *Form) (map[string]any, bool) { asked++; return nil, true })
	m := &message{ID: json.RawMessage("1"), Method: "elicitation/create", Params: map[string]any{"message": "x"}}
	for n, calls := range [][]*context.Context{{}, {&call}, {&call, &other}} {
		clear(c.asking)
		for _, p := range calls {
			c.asking[p] = true
		}
		asked = 0
		reply := c.answer(context.Background(), m)
		if accepted := strings.Contains(string(reply.Result), "accept"); accepted != (n == 1) || asked != map[bool]int{true: 1}[n == 1] {
			t.Errorf("%d calls: %s, asked %d", n, reply.Result, asked)
		}
	}
	c.busy.Store(true)
	if reply := c.answer(call, m); reply.Error == nil {
		t.Error("two questions at once")
	}
}

// The time a person takes for an answer does not count for MCP_TOOL_TIMEOUT;
// the server's own does, before and after.
func TestTimeoutWaitsForThePerson(t *testing.T) {
	t.Setenv("MCP_TOOL_TIMEOUT", "300")
	answered := false
	tool := BoundTool{call: func(ctx context.Context, _ json.RawMessage) (*CallResult, error) {
		ask, _ := ctx.Value(askerKey{}).(Asker)
		if _, ok := ask(ctx, &Form{}); !ok || ctx.Err() != nil {
			t.Error("the call ended while the person was reading")
		}
		answered = true
		<-ctx.Done() // the server hangs
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := tool.Call(WithAsker(ctx, func(ctx context.Context, _ *Form) (map[string]any, bool) {
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(900 * time.Millisecond):
			return nil, true
		}
	}), nil)
	if !answered || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "MCP_TOOL_TIMEOUT") || ctx.Err() != nil {
		t.Errorf("answered %v, then %v", answered, err)
	}
}
