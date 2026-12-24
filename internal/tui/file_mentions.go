package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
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
		return p.pastesLost || m.namesOther(w) || slices.ContainsFunc(p.pasted, func(s string) bool {
			return s != argument && strings.Contains(bare(s), "@"+bare(w))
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
func ArgumentMentions(argument, workspace string, addDirs []string) string {
	words := findMentions(argument)
	if len(words) == 0 {
		return ""
	}
	repos := workspaceRepos(workspace, addDirs, 20)
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return namesRepo(w, repos) }), "\n")
}

// withoutRead is a prompt that /rewind put back, without the mentions that
// were the person's when it was sent: files has a line for each. Those still
// count when it is sent again.
func withoutRead(prompt string, files []string) string {
	for _, w := range findMentions(prompt) {
		if slices.ContainsFunc(files, func(l string) bool { return strings.Contains(l, " "+w+" (") }) {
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

// typedPrompt is the prompt of a transcript entry as the person typed it, and
// the lines for the files that went with it.
func typedPrompt(entry map[string]any) (string, []string) {
	content, _ := entry["content"].(string)
	added := func(key string) *int {
		n, ok := entry[key].(float64)
		if !ok {
			return nil
		}
		i := int(n)
		return &i
	}
	content, files := skills.CutMentions(content, added("mention_bytes"))
	return skills.Typed(content, added("command_bytes")), files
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
