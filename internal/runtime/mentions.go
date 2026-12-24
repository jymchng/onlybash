package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

// A file the person mentions with @ goes with the prompt, as in Claude Code,
// so that the agent does not spend a call on reading it.

const (
	mentionTokens  = 25_000 // most of one file: Claude Code's limit
	mentionEntries = 200    // most names of one folder
)

// mentionFiles reads the files that mentions name. lines are what the
// conversation shows, one for each: "Read a.txt (12 lines)". block goes at the end of the prompt. named
// are the absolute paths the person typed: only these may lie outside the
// working folders. A mention that is no file stays text and is not reported.
func (e *EngineImpl) mentionFiles(ctx context.Context, cfg *Config, st *runState, mentions, named []string) (lines []string, block string) {
	if len(mentions) == 0 {
		return nil, ""
	}
	room := math.MaxInt
	if cfg.AutoCompactTokens > 0 {
		room = cfg.AutoCompactTokens * 4 / 2 // half of the conversation
	}
	if most := effectiveMaxInputBytes(cfg.Execution); most > 0 {
		room = min(room, most/2)
	}
	entries := st.tr.Entries()
	var blocks []string
	seen := map[string]bool{}
	skipped := false
	for _, word := range mentions[:min(len(mentions), core.MaxFileMentions)] {
		abs, ok := mentionPath(cfg, word)
		if !ok || seen[abs] {
			continue
		}
		seen[abs] = true
		line, text, why := e.mentionFile(ctx, cfg, st.ws, word, abs, slices.Contains(named, abs))
		switch {
		case line == "" && why == "":
			continue // no file
		case why != "":
		case slices.ContainsFunc(entries, func(en TranscriptEntry) bool { return strings.Contains(en.Content, text) }):
			line += ", unchanged"
		case len(text) > room:
			why = humanBytes(len(text)) + ": too much for one message"
		default:
			room -= len(text)
			blocks = append(blocks, text)
		}
		if why != "" {
			line, skipped = "Not read "+word+" ("+why, true
		}
		lines = append(lines, line+")")
	}
	if len(lines) == 0 {
		return nil, ""
	}
	var b strings.Builder
	b.WriteString(skills.MentionsOpen + strings.Join(lines, "\n"))
	b.WriteString("\n\nThe user named these files with @ in the message above. The text of one that is unchanged is further up.")
	if skipped {
		b.WriteString(" What was not read for its size or because mentions are off you may read with bash, a long file in parts. Do not work around a rule or a refusal.")
	}
	if len(blocks) > 0 {
		b.WriteString(" The contents, as they are now:\n\n" + strings.Join(blocks, "\n"))
	}
	b.WriteString(skills.MentionsClose)
	// A file's name may not be UTF-8; saved, the block would have another length.
	return lines, strings.ToValidUTF8(b.String(), "\uFFFD")
}

// addedBytes is TranscriptEntry.MentionBytes or CommandBytes for what the
// runtime added to a prompt.
func addedBytes(added string) *int {
	if added == "" {
		return nil
	}
	n := len(added)
	return &n
}

// mentionPath is the absolute path a mention means. There is none for a
// network path: looking there can reach another computer (see namedImage).
func mentionPath(cfg *Config, word string) (string, bool) {
	if word == "" || strings.ContainsAny(word, "\n\x00") {
		return "", false
	}
	abs := expandHome(word)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cfg.Workspace, abs)
	}
	abs = filepath.Clean(abs)
	s := filepath.ToSlash(abs)
	if !within(cfg.Workspace, abs) && (strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/net/")) {
		return "", false
	}
	return abs, true
}

// mentionFile reads one file or folder: the line for the conversation, up to
// its closing bracket, and the text for the model, or why it is left out.
// Without a line and a why there is no such file.
func (e *EngineImpl) mentionFile(ctx context.Context, cfg *Config, ws *Workspace, word, abs string, named bool) (line, text, why string) {
	real, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrPermission) {
		return "", "", "permission denied"
	}
	if err != nil {
		return "", "", ""
	}
	if cfg.MentionsOff {
		return "", "", "mentions are turned off"
	}
	decision, rule := cfg.Rules.decide("read", abs, cfg.Workspace)
	if decision == ruleDeny {
		return "", "", "denied by the rule " + strconv.Quote(rule)
	}
	if decision != ruleAllow {
		inside := within(cfg.Workspace, abs)
		path := abs
		if inside {
			path, _ = filepath.Rel(cfg.Workspace, abs)
		}
		if _, err := resolveWorkspacePath(ws, cfg, path); err != nil {
			fi, lerr := os.Lstat(abs)
			switch {
			case inside || slices.ContainsFunc(cfg.ExtraDirs, func(d string) bool { return within(d, abs) }):
				return "", "", "a link to a place outside the working folders"
			case !named:
				return "", "", "outside the working folders"
			case lerr != nil || fi.Mode()&os.ModeSymlink != 0:
				return "", "", "a link to another file"
			}
		}
	}
	if err := checkHostFile(cfg, real, false); err != nil {
		return "", "", "the sandbox hides it"
	}
	if r := e.permitRead(ctx, cfg, "read", abs); r != nil {
		return "", "", "not permitted"
	}
	info, err := os.Stat(real)
	switch {
	case err != nil:
		return "", "", "it cannot be read"
	case info.IsDir():
		return mentionFolder(cfg, word, real)
	case !info.Mode().IsRegular():
		return "", "", "not a file"
	case EstimateTokens(int(min(info.Size(), math.MaxInt32))) > mentionTokens:
		return "", "", humanBytes(int(info.Size())) + ": more than 25,000 tokens"
	}
	data, err := readHostFile(cfg, real)
	switch {
	case err != nil:
		return "", "", "it cannot be read"
	case EstimateTokens(len(data)) > mentionTokens: // it grew
		return "", "", humanBytes(len(data)) + ": more than 25,000 tokens"
	case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
		return "", "", humanBytes(len(data)) + ", not text"
	}
	n := countLines(string(data))
	return fmt.Sprintf("Read %s (%d %s", word, n, pluralWord(n, "line", "lines")),
		fmt.Sprintf("<file path=%q>\n%s\n</file>", word, bytes.TrimSuffix(data, []byte("\n"))), ""
}

// mentionFolder lists the names in a folder, without those a rule or the
// sandbox denies.
func mentionFolder(cfg *Config, word, dir string) (line, text, why string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", "it cannot be read"
	}
	var b strings.Builder
	shown, denied, more := 0, 0, 0
	for i, en := range entries {
		if shown == mentionEntries {
			more = len(entries) - i
			fmt.Fprintf(&b, "… and %d more\n", more)
			break
		}
		path := filepath.Join(dir, en.Name())
		if d, _ := cfg.Rules.decide("read", path, cfg.Workspace); d == ruleDeny || checkHostFile(cfg, path, false) != nil {
			denied++
			continue
		}
		name := en.Name()
		if en.IsDir() {
			name += "/"
		}
		b.WriteString(strings.ReplaceAll(name, "\n", "?") + "\n")
		shown++
	}
	line = fmt.Sprintf("Listed %s (%d %s", word, shown, pluralWord(shown, "name", "names"))
	if more > 0 {
		line += fmt.Sprintf(" of %d", len(entries))
	}
	if denied > 0 {
		line += fmt.Sprintf(", %d denied", denied)
	}
	return line, fmt.Sprintf("<folder path=%q>\n%s</folder>", word, b.String()), ""
}
