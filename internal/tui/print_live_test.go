package tui

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Each step is one tool.output tail; want is all that was printed.
func TestLiveOutputLines(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		tails []string
		step  time.Duration
		bytes int // printed before the first tail's end; 1 when not given
		want  string
	}{
		"new lines once":         {tails: []string{"a", "a\nb", "a\nb\nc\nd"}, want: "a|b|c|d"},
		"sliding window":         {tails: []string{"1\n2\n3\n4", "3\n4\n5\n6"}, want: "1|2|3|4|5|6"},
		"cut first line":         {tails: []string{"long one\ntwo", "one\ntwo\nthree"}, want: "long one|two|three"},
		"repeated lines":         {tails: []string{"x\nx\nx", "x\nx\ny"}, want: "x|x|x|y"},
		"lines went by":          {tails: []string{"1\n2", "8\n9"}, want: "1|2|…|8|9"},
		"line completed":         {tails: []string{"a\ntest", "a\ntest ok\nb"}, want: "a|test|test ok|b"},
		"bar, last state":        {tails: []string{"get\n10%", "get\n50%", "get\n100%"}, want: "get|10%|100%"},
		"bar, then a line":       {tails: []string{"10%", "50%", "100%\ndone"}, want: "10%|100%|done"},
		"bar held, then line":    {tails: []string{"10%", "100%", "100%\ndone"}, want: "10%|100%|done"},
		"slow bar":               {tails: []string{"10%", "50%", "90%"}, step: liveRedrawEvery, want: "10%|50%|90%"},
		"control characters":     {tails: []string{"\x1b[31mred\x1b[0m\a\u202e\tx"}, want: "red\tx"},
		"long before it is seen": {tails: []string{"1\n2\n3\n4\n5\n6\n7\n8"}, bytes: 100, want: "…|1|2|3|4|5|6|7|8"},
		"eight lines in all":     {tails: []string{"1\n2\n3\n4\n5\n6\n7\n8"}, bytes: 16, want: "1|2|3|4|5|6|7|8"},
		"blank":                  {tails: []string{"", " \n"}, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			l := NewLiveOutput(&buf)
			now := time.Unix(0, 0)
			l.now = func() time.Time { return now }
			for i, tail := range tc.tails {
				ev := &core.Event{Type: "tool.output", Data: map[string]any{"tool_call_id": "c1", "tail": tail, "total_bytes": float64(max(tc.bytes, 1) + i)}}
				l.See(ev)
				l.See(ev) // a replay prints nothing
				now = now.Add(tc.step)
			}
			l.See(&core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1"}})
			got := strings.ReplaceAll(strings.TrimSuffix(strings.ReplaceAll(buf.String(), "  ⎿ ", ""), "\n"), "\n", "|")
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// -p --verbose shows the lines on stderr with text output only; stdout is
// the same with and without it, in every format.
func TestPrintVerboseLiveOutput(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents/agt_1/tasks", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"tsk_1","state":"CREATED"}`)
	})
	mux.HandleFunc("/v1/tasks/tsk_1/events/stream", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i, ev := range []string{
			`"type":"tool.start","data":{"tool_call_id":"c1","tool":"bash","arguments":"{}"}`,
			`"type":"tool.output","data":{"tool_call_id":"c1","tail":"building","total_bytes":9}`,
			`"type":"tool.end","data":{"tool_call_id":"c1","summary":"ok"}`,
			`"type":"task.completed","data":{"output":"the answer","elapsed_ms":5}`,
		} {
			fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,%s}\n\n", i+1, i+1, ev)
		}
	})
	mux.HandleFunc("/v1/tasks/tsk_1/result", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"task_id":"tsk_1","state":"COMPLETED","output":"the answer"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for _, format := range []string{"text", "json", "stream-json"} {
		print := func(verbose bool) (string, string) {
			var out, errb bytes.Buffer
			if err := runPlain(t.Context(), &Options{Client: client.New(srv.URL), AgentID: "agt_1", InitialPrompt: "hi",
				PrintResult: true, OutputFormat: format, Verbose: verbose, Out: &out, Err: &errb}); err != nil {
				t.Fatal(err)
			}
			return sameUUID(out.String()), errb.String()
		}
		quiet, quietErr := print(false)
		out, errOut := print(true)
		if out != quiet || quietErr != "" {
			t.Fatalf("%s: stdout %q, without --verbose %q (stderr %q)", format, out, quiet, quietErr)
		}
		want := ""
		if format == "text" {
			want = "  ⎿ building\n"
		}
		if errOut != want {
			t.Fatalf("%s: stderr %q, want %q", format, errOut, want)
		}
	}
}
