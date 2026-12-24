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

// mentionedFile is what became of one mention.
type mentionedFile struct {
	line    string // the conversation shows it: "Read a.txt (12 lines)"
	leftOut bool
	block   string // the model gets it as well
}

const tooLong = ": more than 25,000 tokens"

func leftOut(word, why string) (mentionedFile, bool) {
	return mentionedFile{line: "Not read " + word + " (" + why + ")", leftOut: true}, true
}

// mentionFiles reads the files that mentions name. files is for events: what
// the conversation shows for each. block goes at the end of the prompt. named
// are the absolute paths the person typed: only these may lie outside the
// working folders. A mention that is no file stays text and is not reported.
func (e *EngineImpl) mentionFiles(ctx context.Context, cfg *Config, st *runState, mentions, named []string) (files []map[string]any, block string) {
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
	var lines, blocks []string
	seen := map[string]bool{}
	skipped := false
	for _, word := range mentions[:min(len(mentions), core.MaxFileMentions)] {
		abs, ok := mentionPath(cfg, word)
		if !ok || seen[abs] {
			continue
		}
		seen[abs] = true
		f, ok := e.mentionFile(ctx, cfg, st.ws, word, abs, slices.Contains(named, abs))
		if !ok {
			continue
		}
		switch {
		case f.block == "":
		case slices.ContainsFunc(entries, func(en TranscriptEntry) bool { return strings.Contains(en.Content, f.block) }):
			f.line, f.block = strings.TrimSuffix(f.line, ")")+", unchanged)", ""
		case len(f.block) > room:
			f, _ = leftOut(word, humanBytes(len(f.block))+": too much for one message")
		default:
			room -= len(f.block)
			blocks = append(blocks, f.block)
		}
		skipped = skipped || f.leftOut
		lines = append(lines, f.line)
		files = append(files, map[string]any{"text": f.line, "left_out": f.leftOut})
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
	return files, b.String()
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

// mentionFile reads one file or folder; ok is false when there is none.
func (e *EngineImpl) mentionFile(ctx context.Context, cfg *Config, ws *Workspace, word, abs string, named bool) (f mentionedFile, ok bool) {
	real, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrPermission) {
		return leftOut(word, "permission denied")
	}
	if err != nil {
		return f, false
	}
	if cfg.MentionsOff {
		return leftOut(word, "mentions are turned off")
	}
	decision, rule := cfg.Rules.decide("read", abs, cfg.Workspace)
	if decision == ruleDeny {
		return leftOut(word, "denied by the rule "+strconv.Quote(rule))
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
				return leftOut(word, "a link to a place outside the working folders")
			case !named:
				return leftOut(word, "outside the working folders")
			case lerr != nil || fi.Mode()&os.ModeSymlink != 0:
				return leftOut(word, "a link to another file")
			}
		}
	}
	if err := checkHostFile(cfg, real, false); err != nil {
		return leftOut(word, "the sandbox hides it")
	}
	if r := e.permitRead(ctx, cfg, "read", abs); r != nil {
		return leftOut(word, "not permitted")
	}
	info, err := os.Stat(real)
	switch {
	case err != nil:
		return leftOut(word, "it cannot be read")
	case info.IsDir():
		return mentionFolder(cfg, word, real)
	case !info.Mode().IsRegular():
		return leftOut(word, "not a file")
	case EstimateTokens(int(min(info.Size(), math.MaxInt32))) > mentionTokens:
		return leftOut(word, humanBytes(int(info.Size()))+tooLong)
	}
	data, err := readHostFile(cfg, real)
	switch {
	case err != nil:
		return leftOut(word, "it cannot be read")
	case EstimateTokens(len(data)) > mentionTokens: // it grew
		return leftOut(word, humanBytes(len(data))+tooLong)
	case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
		return leftOut(word, humanBytes(len(data))+", not text")
	}
	text := string(data)
	f.line = fmt.Sprintf("Read %s (%d %s)", word, countLines(text), pluralWord(countLines(text), "line", "lines"))
	f.block = fmt.Sprintf("<file path=%q>\n%s\n</file>", word, strings.TrimSuffix(text, "\n"))
	return f, true
}

// mentionFolder lists the names in a folder, without those a rule or the
// sandbox denies.
func mentionFolder(cfg *Config, word, dir string) (f mentionedFile, ok bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return leftOut(word, "it cannot be read")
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
	f.line = fmt.Sprintf("Listed %s (%d %s", word, shown, pluralWord(shown, "name", "names"))
	if more > 0 {
		f.line += fmt.Sprintf(" of %d", len(entries))
	}
	if denied > 0 {
		f.line += fmt.Sprintf(", %d denied", denied)
	}
	f.line += ")"
	f.block = fmt.Sprintf("<folder path=%q>\n%s</folder>", word, b.String())
	return f, true
}
