package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// "@docs/note.txt" in a prompt brings the file along, as in Claude Code. The
// client says which mentions a person typed (core.MetaFileMentions); the
// runtime looks them up and reads them.

// findMentions are the words after an @ in text, each once, without quotes
// and the punctuation behind them. The @ starts a word: an e-mail address has
// none.
func findMentions(text string) []string {
	var out []string
	for i := 0; i < len(text) && len(out) < core.MaxFileMentions; {
		if strings.IndexByte(" \t\r\n", text[i]) >= 0 {
			i++
			continue
		}
		start := i
		for i < len(text) && strings.IndexByte("([{<", text[i]) >= 0 {
			i++
		}
		if i == len(text) || text[i] != '@' {
			if n := strings.IndexAny(text[start:], " \t\r\n"); n >= 0 {
				i = start + n
				continue
			}
			break
		}
		word, end := shellWord(text, i+1)
		if end < len(text) && text[end] == '#' { // behind quotes: @"my notes.txt"#10-20
			tail, at := shellWord(text, end)
			if _, _, _, ok := core.MentionLines(word + tail); ok {
				word, end = word+tail, at
			}
		}
		if word != "" && !strings.ContainsAny(word, "\n\x00") && !slices.Contains(out, word) {
			out = append(out, word)
		}
		i = max(end, i+1)
	}
	return out
}

// fileMentions are the mentions in text that may be files and that the person
// typed. The names of agents, MCP servers and repositories keep their meaning.
func (m *model) fileMentions(text string) []string {
	argument := "argument: " + m.opts.InitialPrompt // not piped in: it counts
	p := *m.provenance                              // on a copy: the burst may go on
	p.endBurst()
	bare := strings.NewReplacer(`\`, "", "'", "", `"`, "", "`", "").Replace
	return slices.DeleteFunc(findMentions(text), func(w string) bool {
		file, _, _, ok := core.MentionLines(w)
		if !ok {
			file = w
		}
		return p.pastesLost || m.namesOther(w) || slices.ContainsFunc(p.pasted, func(s string) bool {
			return s != argument && strings.Contains(bare(s), "@"+bare(file))
		})
	})
}

func (m *model) namesOther(word string) bool {
	for _, d := range m.agentDefs {
		if d.Name == word {
			return true
		}
	}
	for _, a := range m.knownAgents {
		if a.Name == word || a.ID == word {
			return true
		}
	}
	for _, s := range m.mcpStatus {
		if s.Name == word {
			return true
		}
	}
	return namesRepo(word, m.repos)
}

func namesRepo(word string, repos []string) bool {
	return slices.ContainsFunc(repos, func(r string) bool { return repoMentionName(r, repos) == word })
}

// ArgumentMentions are the mentions in a prompt given on the command line, for
// core.MetaFileMentions. The daemon leaves out agents and MCP servers.
// With print set an MCP resource stays text, as in Claude Code.
func ArgumentMentions(argument, workspace string, addDirs []string, print bool) string {
	words := findMentions(argument)
	if len(words) == 0 {
		return ""
	}
	repos := workspaceRepos(workspace, addDirs, 20)
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return namesRepo(w, repos) || print && strings.Contains(w, "://") }), "\n")
}

// withoutRead is a prompt that /rewind put back, without the mentions that
// were the person's when it was sent: files has a line for each. Those still
// count when it is sent again.
func withoutRead(prompt string, files []string) string {
	for _, w := range findMentions(prompt) {
		if slices.ContainsFunc(files, func(l string) bool { return strings.Contains(l, " "+w+" (") }) {
			if file, _, _, ok := core.MentionLines(w); ok {
				prompt = strings.ReplaceAll(prompt, `@"`+file+`"`+w[len(file):], "")
			}
			prompt = strings.ReplaceAll(strings.ReplaceAll(prompt, `@"`+w+`"`, ""), "@"+w, "")
		}
	}
	return prompt
}

// sayFilesLeftOut says, for a run without a screen, which files did not go
// along.
func sayFilesLeftOut(data map[string]any) {
	for _, l := range anyStrings(data["files"]) {
		if strings.HasPrefix(l, "Not read ") {
			fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+termtext.Printable(l))
		}
	}
}

// shownOf is what a person sees of a user entry of a transcript.
func shownOf(entry map[string]any) core.Shown {
	content, _ := entry["content"].(string)
	if entry["task_id"] == nil && entry["shown"] == nil && runtime.IsSummary(content) {
		_, summary, _ := strings.Cut(content, "Summary:\n")
		title := i18n.T("Summary of earlier messages (they were compacted)")
		if runtime.IsPartSummary(content) {
			title = i18n.T("Summarized conversation")
		}
		return core.Shown{Notices: []core.Notice{{Text: title, Detail: summary}}}
	}
	var e struct {
		Shown    *core.Shown `json:"shown"`
		Mentions *int        `json:"mention_bytes"`
		Marks    *int        `json:"command_bytes"`
	}
	if b, err := json.Marshal(map[string]any{"shown": entry["shown"], "mention_bytes": entry["mention_bytes"], "command_bytes": entry["command_bytes"]}); err == nil {
		_ = json.Unmarshal(b, &e)
	}
	return skills.ShownOf(content, e.Shown, e.Mentions, e.Marks)
}

// noticeRow draws a notice as it stood in the conversation when it came.
func noticeRow(o *Options, n core.Notice) string {
	st := stylesFor(o)
	dot := st.accent
	switch n.State {
	case "completed":
		dot = st.green
	case "failed":
		dot = st.red
	case "stopped":
		dot = st.yellow
	}
	row := dot.Render("●") + " " + termtext.Printable(n.Text) + "\n"
	if n.Detail != "" {
		row += RenderToolResult(o, fitWidth(termtext.Printable(previewOneLine(n.Detail)), previewCells), nil)
	}
	return row
}

// promptFiles draws under a prompt what came of the files it mentions.
func promptFiles(o *Options, files []string, width int) string {
	if len(files) == 0 {
		return ""
	}
	room := min(width-6, previewCells)
	files = fitLines(files, room)
	for i, f := range files {
		files[i] = termtext.Printable(f)
	}
	return RenderToolBlock(o, files[0], files[1:], nil, 0, false) + "\n"
}

func (m *model) addPromptFiles(ev *core.Event) {
	if s := promptFiles(&m.opts, anyStrings(ev.Data["files"]), flowWidth); s != "" {
		m.history = append(m.history, s)
	}
}
