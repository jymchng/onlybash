// Package export writes a stored conversation as plain text or Markdown for
// a person to keep. It takes one entry at a time, so memory follows the
// largest entry and the tool calls of one answer, not the conversation.
package export

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// A tool's input or result longer than this is cut, unless Options.All.
const (
	maxLines = 40
	maxBytes = 4000
)

// Options say what is written, and how.
type Options struct {
	Title, Session string
	Time           time.Time
	Markdown       bool // else plain text
	All            bool // tool inputs and results whole
}

// Entry is what is read of a transcript entry.
type Entry struct {
	Role       string `json:"role"`
	Content    string `json:"content"`
	Name       string `json:"name"`
	ToolCallID string `json:"tool_call_id"`
	ToolCalls  []Call `json:"tool_calls"`
	Stopped    bool   `json:"stopped"` // the turn was stopped after it
	Notice     string `json:"notice"`  // said before it: another model, an answer that broke off

	Shown        *core.Shown `json:"shown"`
	MentionBytes *int        `json:"mention_bytes"`
	CommandBytes *int        `json:"command_bytes"`
}

// Call is a tool call.
type Call struct {
	_         [0]func()
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`

	result  string
	hasDone bool
}

// Writer writes entries in their order, each result under its call.
type Writer struct {
	w     io.Writer
	o     Options
	err   error
	n     int
	last  string // the heading last written, in Markdown
	calls []Call // of the last answer: results may still come
}

// New returns a Writer. Nothing is written before the first entry.
func New(w io.Writer, o Options) *Writer { return &Writer{w: w, o: o} }

// Add writes one entry.
func (w *Writer) Add(e Entry) error {
	if e.Stopped {
		defer func() {
			w.flush()
			w.block("Interrupted", "■ ", "Interrupted")
		}()
	}
	if e.Role == "tool" {
		for i := range w.calls {
			if c := &w.calls[i]; c.ID == e.ToolCallID && !c.hasDone {
				c.result, c.hasDone = e.Content, true
				return w.err
			}
		}
		w.flush()
		w.tool(Call{Name: e.Name, result: e.Content, hasDone: true})
		return w.err
	}
	w.flush()
	text := strings.TrimSpace(clean(e.Content))
	typed := e.Role == "user" && e.Shown != nil && e.Shown.Text != "" // else a notice is written whole
	if typed {
		for _, n := range e.Shown.Notices {
			w.block("Notice", "※ Notice\n", strings.TrimSpace(clean(n.Text+"\n"+n.Detail)))
		}
	}
	if e.Notice != "" && e.Role != "system" {
		w.block("Notice", "※ Notice\n", strings.TrimSpace(clean(e.Notice)))
	}
	switch {
	case e.Role == "system" || text == "" && len(e.ToolCalls) == 0:
		return w.err
	case text == "":
	case e.Role != "user":
		w.block("Assistant", "● ", text)
	case runtime.IsPartSummary(e.Content):
		w.block("Summarized conversation", "※ Summarized conversation\n", text)
	case runtime.IsSummary(e.Content):
		w.block("Summary of earlier messages", "※ Summary of earlier messages (they were compacted)\n", text)
	case !typed && (e.Shown != nil && len(e.Shown.Files) == 0 || strings.HasPrefix(text, "<task-notification>") || strings.HasPrefix(text, "<system-reminder>")):
		w.block("Notice", "※ Notice\n", text)
	default:
		// Of a mentioned file the line, as in the conversation.
		shown := skills.ShownOf(e.Content, e.Shown, e.MentionBytes, e.CommandBytes)
		w.block("User", "❯ ", strings.TrimSpace(clean(shown.Text+"\n\n"+strings.Join(shown.Files, "\n"))))
	}
	w.calls = append(w.calls, e.ToolCalls...)
	return w.err
}

// Close writes what is held back. It returns how many parts were written; 0
// is an empty conversation.
func (w *Writer) Close() (int, error) {
	w.flush()
	return w.n, w.err
}

//go:noinline
func (w *Writer) flush() {
	for _, c := range w.calls {
		w.tool(c)
	}
	w.calls = nil
}

//go:noinline
func (w *Writer) print(format string, args ...any) {
	if w.err == nil {
		_, w.err = fmt.Fprintf(w.w, format, args...)
	}
}

// part counts a part; before the first comes the head.
func (w *Writer) part() {
	if w.n++; w.n > 1 {
		return
	}
	title := strings.Join(strings.Fields(clean(w.o.Title)), " ")
	if title == "" {
		title = "Conversation"
	}
	when := w.o.Time.Format("2006-01-02 15:04 MST")
	if w.o.Markdown {
		w.print("# %s\n\nSession `%s`, exported from OnlyBash on %s.\n\n", title, w.o.Session, when)
	} else {
		w.print("%s\nSession %s, exported from OnlyBash on %s.\n\n", title, w.o.Session, when)
	}
}

func (w *Writer) heading(name string) {
	if w.last != name {
		w.print("## %s\n\n", name)
		w.last = name
	}
}

func (w *Writer) block(name, mark, text string) {
	w.part()
	if w.o.Markdown {
		w.heading(name)
		w.print("%s\n\n", text)
		return
	}
	w.print("%s\n\n", indent(mark+text, "  "))
}

func (w *Writer) tool(c Call) {
	w.part()
	name := strings.Join(strings.Fields(clean(c.Name)), " ")
	if name == "" {
		name = "tool"
	}
	input, result := w.fields(c.Arguments), "(no result)"
	if c.hasDone {
		if result = w.fields(c.result); result == "" {
			result = "(empty)"
		}
		if left := LeftOut(c.result); left != "" {
			result += "\n" + left
		}
	}
	if w.o.Markdown {
		w.heading("Assistant")
		w.print("**Tool: %s**\n\n", name)
		if input != "" {
			w.print("%s\n\n", fenced(input))
		}
		w.print("Result:\n\n%s\n\n", fenced(result))
		return
	}
	w.print("● Tool: %s\n", name)
	if input != "" {
		w.print("    %s\n", indent(input, "    "))
	}
	w.print("  ⎿ %s\n\n", indent(result, "    "))
}

// fields lays out a tool's JSON object as "name: value" lines; other text
// stays as it is. It is cut when long.
func (w *Writer) fields(s string) string {
	var obj map[string]json.RawMessage
	var parts []part
	if json.Unmarshal([]byte(s), &obj) == nil && obj != nil {
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var b strings.Builder
		for _, k := range keys {
			from, v := b.Len(), string(obj[k])
			var text string
			if json.Unmarshal(obj[k], &text) == nil { // also null
				v = strings.TrimRight(text, "\n")
			}
			if v == "" {
				continue
			}
			if strings.Contains(v, "\n") {
				v = "\n  " + indent(v, "  ")
			} else {
				v = " " + v
			}
			b.WriteString(clean(k + ":" + v + "\n"))
			parts = append(parts, part{k, from, b.Len()})
		}
		s = b.String()
	}
	if s = clean(s); len(parts) == 0 {
		s = strings.TrimSpace(s)
	}
	s = strings.TrimRight(s, " \n")
	if !w.o.All {
		s = shorten(s, parts)
	}
	return s
}

// part is where a field stands in the text.
type part struct {
	name     string
	from, to int
}

// missing names the fields that end after end, at most four.
func missing(parts []part, end int) string {
	var names []string
	for _, p := range parts {
		switch {
		case p.to <= end:
		case p.from < end:
			names = append(names, "the rest of "+p.name)
		default:
			names = append(names, p.name)
		}
	}
	if n := len(names) - 4; n > 0 {
		names = append(names[:4], fmt.Sprintf("%d other fields", n))
	}
	if n := len(names); n > 1 {
		return ": " + strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	} else if n == 1 {
		return ": " + names[0]
	}
	return ""
}

// shorten cuts a long text and says how much is missing, and of what.
func shorten(s string, parts []part) string {
	end := 0
	for range maxLines {
		i := strings.IndexByte(s[end:], '\n')
		if i < 0 {
			end = len(s)
			break
		}
		end += i + 1
	}
	if end > maxBytes {
		for end = maxBytes; !utf8.RuneStart(s[end]); end-- {
		}
	}
	if end == len(s) {
		return s
	}
	return strings.TrimRight(s[:end], "\n") + fmt.Sprintf("\n[… %s more%s; export with --all for all of it]", Size(int64(len(s)-end)), missing(parts, end))
}

// Size is "812 bytes", "4.2 KB" or "3.1 MB".
func Size(n int64) string {
	switch {
	case n == 1:
		return "1 byte"
	case n < 1000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1f KB", float64(n)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1_000_000)
}

func indent(s, by string) string {
	lines := strings.Split(s, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = by + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// fenced puts s in a code block that its own backticks cannot end.
func fenced(s string) string {
	fence, run := 3, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		fence = max(fence, run+1)
	}
	f := strings.Repeat("`", fence)
	return f + "text\n" + s + "\n" + f
}

var colours = lazyregexp.New("\x1b\\[[0-9:;]*m")

// clean leaves nothing that a terminal would act on.
func clean(s string) string { return colours.ReplaceAllString(termtext.Filter(s), "") }
