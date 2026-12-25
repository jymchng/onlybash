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
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// A file the person mentions with @ goes with the prompt, as in Claude Code,
// so that the agent does not spend a call on reading it.

const (
	mentionTokens  = 25_000   // most of one file: Claude Code's limit
	mentionEntries = 200      // most names of one folder
	mentionLongest = 32 << 20 // bytes of a file that lines are taken from
)

// mentionFiles reads the files that mentions name. lines are what the
// conversation shows, one for each: "Read a.txt (12 lines)". block goes at the end of the prompt. named
// are the absolute paths the person typed: only these may lie outside the
// working folders. images are the pictures and pages among them. A mention that is no file stays text and is not reported.
func (e *EngineImpl) mentionFiles(ctx context.Context, cfg *Config, st *runState, mentions, named []string) (lines []string, block string, images []ImageRef) {
	if len(mentions) == 0 {
		return nil, "", nil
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
		l, uri := mcp.Mentioned(cfg.MCP, word)
		whole, ok := word, true
		if l == nil {
			whole, ok = mentionPath(cfg, word)
		}
		if !ok || seen[whole] {
			continue
		}
		seen[whole] = true
		abs, part := whole, (*linesOf)(nil)
		if l != nil {
			// no file
		} else if path, first, last, ok := core.MentionLines(word); ok {
			if _, err := os.Stat(whole); err != nil { // else a file has this name
				if abs, ok = mentionPath(cfg, path); !ok {
					continue
				}
				part = &linesOf{path, first, last}
			}
		}
		var line, text, why string
		var shown []ImageRef
		if l != nil {
			line, text, why = e.mentionResource(ctx, cfg, l, word, uri)
		} else {
			line, text, why, shown = e.mentionFile(ctx, cfg, st.ws, word, abs, part, slices.Contains(named, whole) || slices.Contains(named, abs))
		}
		size := len(text)
		for _, r := range shown {
			size += 4 * r.tokens()
		}
		switch {
		case line == "" && why == "":
			continue // no file
		case why != "":
		case len(shown) == 0 && slices.ContainsFunc(entries, func(en TranscriptEntry) bool { return strings.Contains(en.Content, text) }):
			line += ", unchanged"
		case size > room || len(images) > 0 && len(images)+len(shown) > maxSentImages:
			why = humanBytes(size) + ": too much for one message"
		default:
			room -= size
			images = append(images, shown...)
			blocks = append(blocks, text)
		}
		if why != "" {
			line, skipped = "Not read "+word+" ("+why, true
		}
		lines = append(lines, line+")")
	}
	if len(lines) == 0 {
		return nil, "", nil
	}
	var b strings.Builder
	b.WriteString(skills.MentionsOpen + strings.Join(lines, "\n"))
	b.WriteString("\n\nThe user named these with @ in the message above. The text of one that is unchanged is further up.")
	if skipped {
		b.WriteString(" What was not read for its size or because mentions are off you may read with bash or view_image, a long file in parts. Do not work around a rule or a refusal.")
	}
	if len(blocks) > 0 {
		b.WriteString(" The contents, as they are now:\n\n" + strings.Join(blocks, "\n"))
	}
	b.WriteString(skills.MentionsClose)
	// A file's name may not be UTF-8; saved, the block would have another length.
	return lines, strings.ToValidUTF8(b.String(), "\uFFFD"), images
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

// linesOf is what a mention wants of the file path: the lines first to last.
type linesOf struct {
	path        string
	first, last int
}

// mentionFile reads one file or folder, or part of a file: the line for the
// conversation, up to its closing bracket, and the text for the model, or why
// it is left out. Without a line and a why there is no such file.
func (e *EngineImpl) mentionFile(ctx context.Context, cfg *Config, ws *Workspace, word, abs string, part *linesOf, named bool) (line, text, why string, images []ImageRef) {
	real, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrPermission) {
		return "", "", "permission denied", nil
	}
	if err != nil {
		return "", "", "", nil
	}
	if cfg.MentionsOff {
		return "", "", "mentions are turned off", nil
	}
	decision, rule := cfg.Rules.decide("read", abs, cfg.Workspace)
	if decision == ruleDeny {
		return "", "", "denied by the rule " + strconv.Quote(rule), nil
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
				return "", "", "a link to a place outside the working folders", nil
			case !named:
				return "", "", "outside the working folders", nil
			case lerr != nil || fi.Mode()&os.ModeSymlink != 0:
				return "", "", "a link to another file", nil
			}
		}
	}
	if err := checkHostFile(cfg, real, false); err != nil {
		return "", "", "the sandbox hides it", nil
	}
	if r := e.permitRead(ctx, cfg, "read", abs); r != nil {
		return "", "", "not permitted", nil
	}
	info, err := os.Stat(real)
	switch {
	case err != nil:
		return "", "", "it cannot be read", nil
	case info.IsDir() && part != nil:
		return "", "", "a folder has no lines", nil
	case info.IsDir():
		line, text, why = mentionFolder(cfg, word, real)
		return line, text, why, nil
	case !info.Mode().IsRegular():
		return "", "", "not a file", nil
	case part == nil && documentKind(real) != "":
		doc, text, why := e.mentionDocument(ctx, cfg, ws, word, real)
		if why != "" {
			return "", "", why, nil
		}
		return "Read " + word + " (" + doc.about, text, "", doc.images
	case part != nil && info.Size() > mentionLongest:
		return "", "", humanBytes(int(info.Size())) + ": too long to look for lines", nil
	case part == nil && EstimateTokens(int(min(info.Size(), math.MaxInt32))) > mentionTokens:
		return "", "", humanBytes(int(info.Size())) + ": more than 25,000 tokens", nil
	}
	data, err := readHostFile(cfg, real)
	name, lines, note := word, "", ""
	if part != nil && err == nil && bytes.IndexByte(data, 0) < 0 {
		all := countLines(string(data))
		switch {
		case part.first < 1:
			return "", "", "lines count from 1", nil
		case part.first > part.last:
			return "", "", "the first line comes after the last", nil
		case part.first > all:
			return "", "", fmt.Sprintf("the file has %d %s", all, pluralWord(all, "line", "lines")), nil
		case part.last > all:
			note = fmt.Sprintf(", the file ends at line %d", all)
		}
		last := min(part.last, all)
		data = bytes.Join(bytes.SplitAfterN(data, []byte("\n"), last+1)[part.first-1:last], nil)
		name, lines = part.path, fmt.Sprintf(` lines="%d-%d"`, part.first, last)
	}
	switch {
	case err != nil:
		return "", "", "it cannot be read", nil
	case EstimateTokens(len(data)) > mentionTokens: // also when it grew
		return "", "", humanBytes(len(data)) + ": more than 25,000 tokens", nil
	case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
		return "", "", humanBytes(len(data)) + ", not text", nil
	}
	n := countLines(string(data))
	return fmt.Sprintf("Read %s (%d %s%s", word, n, pluralWord(n, "line", "lines"), note),
		fmt.Sprintf("<file path=%q%s>\n%s\n</file>", name, lines, bytes.TrimSuffix(data, []byte("\n"))), "", nil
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
