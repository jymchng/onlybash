package tui

import (
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #215: reaching the top of a resumed conversation costs in line with
// its length, and so does a long streamed answer.

// randomTranscript is n entries with everything that ties one entry to
// another: calls whose results come later or never, ids used again, results
// without a name or an id.
func randomTranscript(r *rand.Rand, n int) []map[string]any {
	var es []map[string]any
	id := func() string {
		switch r.Intn(8) {
		case 0:
			return ""
		case 1, 2:
			return fmt.Sprint("again", r.Intn(4)) // as providers that count from 0 in each turn
		}
		return fmt.Sprint("call", len(es), r.Intn(1000))
	}
	for len(es) < n {
		switch r.Intn(6) {
		case 0:
			es = append(es, map[string]any{"role": "user", "content": strings.Repeat("why is it so? ", r.Intn(12))})
		case 1:
			es = append(es, map[string]any{"role": "assistant", "content": strings.Repeat("It is ", r.Intn(30)) + longAnswer})
		case 2:
			es = append(es, map[string]any{"role": "system", "content": "not shown"})
		default:
			var calls []any
			var results []map[string]any
			for range 1 + r.Intn(4) {
				c, name := id(), []string{"bash", "read", "edit"}[r.Intn(3)]
				calls = append(calls, map[string]any{"id": c, "name": name, "arguments": `{"command":"ls -la /tmp","path":"main.go"}`})
				res := map[string]any{"role": "tool", "tool_call_id": c, "content": fmt.Sprintf(`{"stdout":"line %d\nb\nc\nd\ne\nf","exit_code":%d,"lines":4}`, len(es), r.Intn(2))}
				if r.Intn(2) == 0 {
					res["name"] = name
				}
				if r.Intn(6) > 0 {
					results = append(results, res)
				}
			}
			r.Shuffle(len(results), func(i, j int) { results[i], results[j] = results[j], results[i] })
			es = append(append(es, map[string]any{"role": "assistant", "content": "", "tool_calls": calls}), results...)
		}
	}
	return es[:n]
}

// resumed is a conversation opened with its newest entries.
func resumed(o Options, entries []map[string]any, tail int) model {
	o.SessionID = "ses_x"
	o.History, o.HistoryEarlier = entries[len(entries)-tail:], len(entries)-tail
	m := newModel(o)
	m.width, m.height = 100, 30
	return m
}

// nextEarlier is the load before what is drawn, as the server sends it.
func nextEarlier(m model, entries []map[string]any) earlierLoadedMsg {
	from := max(0, m.earlier.left-EarlierWindow)
	return earlierLoadedMsg{session: "ses_x", offset: from, entries: entries[from:m.earlier.left]}
}

// TestEarlierPartsMatchWhole: after every load, the conversation drawn in
// parts is the one drawn whole, wherever the loads cut it.
func TestEarlierPartsMatchWhole(t *testing.T) {
	for seed := range int64(20) {
		r := rand.New(rand.NewSource(seed))
		entries := randomTranscript(r, 300+r.Intn(700))
		m := resumed(styledOpts(), entries, 1+r.Intn(200))
		_ = m.View()
		for load := 0; m.earlier != nil; load++ {
			if r.Intn(4) == 0 {
				m.width = 60 + r.Intn(80)
			}
			msg := nextEarlier(m, entries)
			m = update(t, m, msg)
			row := ""
			if msg.offset > 0 {
				row = earlierRow(m.styles, msg.offset)
			}
			whole := m
			whole.rc = &renderCache{}
			whole.history = []string{headerMarker, row, renderTranscriptEntries(&m.opts, m.styles, entries[msg.offset:], flowWidth)}
			if got, want := strings.Join(m.displayLines(), "\n"), strings.Join(whole.displayLines(), "\n"); got != want {
				t.Fatalf("seed %d, load %d: drawn in parts it differs from the whole\n--- parts\n%s\n--- whole\n%s", seed, load, stripANSI(got), stripANSI(want))
			}
		}
	}
}

// TestEarlierKeepsTheView: the lines on the screen stay where they are when
// earlier entries arrive above them. When the load also draws the first ones
// again for another width, the top line still holds the same words.
func TestEarlierKeepsTheView(t *testing.T) {
	var entries []map[string]any
	for i := range 1000 {
		var b strings.Builder
		for w := range 60 {
			fmt.Fprintf(&b, "w%d ", i*60+w)
		}
		entries = append(entries, map[string]any{"role": "assistant", "content": b.String()})
	}
	for _, resize := range []bool{false, true} {
		m := resumed(plainOpts(), entries, 200)
		_ = m.View()
		if !resize {
			m = update(t, m, nextEarlier(m, entries)) // the first load draws the tail for this width
		}
		m.scrollBy(1 << 20)
		m.scrollBy(-45) // past the header
		view := func() string { return m.bodyView(m.viewportHeight(), "") }
		word := func(view string) (n int) {
			_, _ = fmt.Sscanf(view[strings.Index(view, "w"):], "w%d", &n)
			return n
		}
		for load := 0; m.earlier != nil; load++ {
			if resize {
				m.width = 60 + 37*(load%3)
			}
			before := view()
			m = update(t, m, nextEarlier(m, entries))
			after := view()
			if !resize && after != before {
				t.Fatalf("load %d: the view moved from\n%s\nto\n%s", load, before, after)
			}
			if a, b := word(before), word(after); max(a-b, b-a) > 25 {
				t.Fatalf("load %d, resize %v: the view moved from word %d to %d", load, resize, a, b)
			}
		}
	}
}

// TestEarlierAfterClear: a load that arrives after /clear changes nothing.
func TestEarlierAfterClear(t *testing.T) {
	entries := userEntries(0, 500)
	m := resumed(plainOpts(), entries, 100)
	msg := nextEarlier(m, entries)
	m.history = []string{headerMarker, "a\n", "b\n", "c\n", "d\n"}
	m = update(t, m, msg)
	if got := strings.Join(m.history[1:], ""); got != "a\nb\nc\nd\n" || m.earlier != nil {
		t.Fatalf("history %q, earlier %v", got, m.earlier)
	}
}

// longTexts are answers of about n bytes.
var longTexts = map[string]func(n int) string{
	"text": func(n int) string { return strings.Repeat("The parser drops the last field of a line. ", n/43) },
	"code": func(n int) string {
		return "```go\n" + strings.Repeat("\tout = append(out, fields[i])\n\n", n/31) + "```\n"
	},
	"table": func(n int) string { return strings.Repeat("| name | yes | it is the first one |\n", n/37) },
	"framed": func(n int) string {
		return "| Name | Good | Why |\n|---|:-:|--:|\n" + strings.Repeat("| **name** | `yes` | it is the first one |\n", n/43)
	},
	"like_row": func(n int) string { return strings.Repeat("● one\ntwo ünï\n\n  ✻ three  \n", n/33) },
}

// stream feeds text to m in pieces of about size bytes and draws each frame.
func stream(m model, text string, size int, frame func(m model)) model {
	for len(text) > 0 {
		n := min(size, len(text))
		for n < len(text) && text[n]&0xC0 == 0x80 {
			n++
		}
		next, _ := m.Update(eventMsg{ev: &core.Event{Type: "model.delta", Data: map[string]any{"text": text[:n]}}})
		m, text = next.(model), text[n:]
		frame(m)
	}
	return m
}

// TestStreamedAnswerMatchesWhole: an answer laid out as it grows is the one
// laid out whole, after each piece, in the main view and in an agent's.
func TestStreamedAnswerMatchesWhole(t *testing.T) {
	for name, text := range longTexts {
		for seed := range int64(2) {
			r := rand.New(rand.NewSource(seed))
			main := newModel(styledOpts())
			main.width, main.height = 20+r.Intn(100), 30
			main.history = []string{headerMarker, []string{"a note\n\n", "a note\n", "unfinished"}[r.Intn(3)]}
			main.startTurn()
			if r.Intn(2) == 0 {
				main.queued = []string{"and then?"}
			}
			_ = stream(main, longAnswer+text(1500), 1+r.Intn(40), func(m model) {
				if r.Intn(10) == 0 {
					m.width = 20 + r.Intn(100)
				}
				want := strings.TrimRight(legacyConversationBody(m), "\n")
				if got := strings.Join(m.displayLines(), "\n"); got != want {
					t.Fatalf("%s, seed %d: got\n%q\nwant\n%q", name, seed, got, want)
				}
			})

			v := agentModel(subagentEntry{TaskID: "t0", AgentID: "agt_x", SessionID: "ses_x", State: core.TaskRunning, Name: "x"})
			v.viewKey, v.view = "t0", &agentView{replay: newAgentReplay(&v)}
			v.view.replay.apply([]replayTask{{ID: "t0", Input: "go", State: core.TaskRunning}})
			v.viewNotes = []string{"● a note\n"}
			_ = stream(v.view.replay.m, longAnswer+text(1500), 1+r.Intn(40), func(m model) {
				v.view.replay.m = m
				want := strings.TrimRight(v.agentViewSpaced(v.contentWidth()), "\n")
				if got := strings.Join(v.displayLines(), "\n"); got != want {
					t.Fatalf("agent view, %s, seed %d: got\n%q\nwant\n%q", name, seed, got, want)
				}
			})
		}
	}
}

// TestAddAnswerKeepsOlderText: a string taken from the answer stays as it was
// when the answer grows or starts again.
func TestAddAnswerKeepsOlderText(t *testing.T) {
	var m model
	m.addAnswer("one")
	first, copied := m.answer, m
	m.addAnswer(" two")
	copied.addAnswer(" other")
	if first != "one" || m.answer != "one two" || copied.answer != "one other" {
		t.Fatalf("%q, %q, %q", first, m.answer, copied.answer)
	}
	m.answer = ""
	m.addAnswer("new")
	if m.answer != "new" || copied.answer != "one other" {
		t.Fatalf("%q, %q", m.answer, copied.answer)
	}
}

// allocated is how many bytes f allocates.
func allocated(f func()) float64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc - before.TotalAlloc)
}

func toTheTop(m model, entries []map[string]any) {
	_ = m.View()
	for m.earlier != nil {
		next, _ := m.Update(nextEarlier(m, entries))
		m = next.(model)
		_ = m.View()
	}
}

func streamAll(text string) {
	m := newModel(styledOpts())
	m.width, m.height = 120, 40
	m.startTurn()
	stream(m, text, 40, func(m model) { _ = m.View() })
}

// TestLongWorkFollowsLength counts allocated bytes, not time: five times the
// entries or the answer allocate about five times as much. Frames cost the
// same each, so they are in line with the length too.
func TestLongWorkFollowsLength(t *testing.T) {
	check := func(name string, small, large float64) {
		if large > small*5*1.4 {
			t.Errorf("%s: %.1f MB, and %.1f MB for five times the length", name, small/1e6, large/1e6)
		}
	}
	entries := randomTranscript(rand.New(rand.NewSource(1)), 5200)
	top := func(n int) float64 {
		es := entries[:n]
		m := resumed(styledOpts(), es, 200)
		return allocated(func() { toTheTop(m, es) })
	}
	check("to the top", top(1200), top(5200))
	for _, name := range []string{"text", "code", "table", "framed"} {
		text := longTexts[name]
		check("streamed "+name, allocated(func() { streamAll(text(20_000)) }), allocated(func() { streamAll(text(100_000)) }))
	}
}

// BenchmarkToTheTop scrolls a resumed conversation to its first entry.
func BenchmarkToTheTop(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("entries=%d", n), func(b *testing.B) {
			entries := randomTranscript(rand.New(rand.NewSource(1)), n)
			b.ReportAllocs()
			for range b.N {
				toTheTop(resumed(styledOpts(), entries, 200), entries)
			}
		})
	}
}

// BenchmarkStreamedAnswer streams an answer in pieces of 40 bytes, with a
// frame for each.
func BenchmarkStreamedAnswer(b *testing.B) {
	for _, name := range []string{"text", "code", "table", "framed"} {
		for _, n := range []int{10_000, 100_000, 1_000_000} {
			b.Run(fmt.Sprintf("%s/bytes=%d", name, n), func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					streamAll(longTexts[name](n))
				}
			})
		}
	}
}
