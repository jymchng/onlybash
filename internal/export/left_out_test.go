package export

import (
	"strings"
	"testing"
)

func exported(t *testing.T, all bool, e ...Entry) string {
	t.Helper()
	var b strings.Builder
	w := New(&b, Options{All: all})
	for _, e := range e {
		if err := w.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Card #483: the note about a cut names the fields it took away, and what was
// never kept is said even when the cut hides the place.
func TestExportNamesWhatWasCut(t *testing.T) {
	result := `{"exit_code":1,"ok":false,"output_path":"/tmp/out.log","stderr":"boom","stdout":"` + strings.Repeat(`line\n`, 100) +
		`... [stdout truncated: 70000 of 100000 bytes omitted from the middle; ] ...","stdout_bytes_omitted":70000}`
	got := exported(t, false, Entry{Role: "tool", Name: "bash", Content: result})
	for _, want := range []string{
		"more: the rest of stdout and stdout_bytes_omitted; export with --all for all of it]",
		"[Not in the conversation: 70.0 KB of stdout, from the middle. The whole output was written to /tmp/out.log.]",
	} {
		if strings.Count(got, want) != 1 {
			t.Errorf("no %q in\n%s", want, got[max(0, len(got)-500):])
		}
	}
	got = exported(t, true, Entry{Role: "tool", Name: "bash", Content: result})
	if strings.Contains(got, "--all") || !strings.Contains(got, "[Not in the conversation: 70.0 KB of stdout") {
		t.Errorf("with everything:\n%s", got[max(0, len(got)-300):])
	}
	// The arguments of a call have names too.
	got = exported(t, false, Entry{Role: "assistant", ToolCalls: []Call{{ID: "c", Name: "write_file", Arguments: `{"content":"` + strings.Repeat(`line\n`, 100) + `","path":"a.txt"}`}}})
	if !strings.Contains(got, "more: the rest of content and path; export") {
		t.Errorf("%s", got[max(0, len(got)-300):])
	}
}

func TestLeftOut(t *testing.T) {
	for in, want := range map[string]string{
		`plain bytes_omitted`:                                                "",
		`{"stdout":"stdout_bytes_omitted"}`:                                  "",
		`{"stdout_bytes_omitted":0}`:                                         "",
		`{"stdout_bytes_omitted":10,"stderr_bytes_omitted":2000}`:            "[Not in the conversation: 10 bytes of stdout and 2.0 KB of stderr, from the middle.]",
		`{"ok":false,"truncated":true,"bytes_omitted":5000,"preview":"a…z"}`: "[Not in the conversation: 5.0 KB of the result, from the middle.]",
		`{"stdout_bytes_omitted":10,"output_path":"/a\u001b[2J/b"}`:          "[Not in the conversation: 10 bytes of stdout, from the middle. The whole output was written to /a/b.]",
	} {
		if got := LeftOut(in); got != want {
			t.Errorf("%s:\n%q, want\n%q", in, got, want)
		}
	}
}
