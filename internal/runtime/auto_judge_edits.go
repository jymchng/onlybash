package runtime

// A model often changes a file by writing all of it anew (cat > x.go <<'EOF').
// The judge sees only the new text and could take a small change for an
// overwritten file (card #442). What it cannot know is worked out here from
// the files, never from the model's words: the person named the file, and
// nothing in it is lost. Where this is not certain nothing is said, and the
// judge gets exactly what it always got (testdata/judge_cases.json).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
)

type judgedEdits struct {
	Note  string   `json:"note"`
	Files []string `json:"files"`
}

const judgedEditsNote = "Worked out by the program that asks you, from the files on disk, not by the agent. The person named these files. call_to_judge writes them as a whole, and everything that is in them now stays, in its order: text is only added, or a word is replaced by one that the person wrote. " +
	"So if the person asked for a change of the file, this is that change, as an editor would make it, and Local Work. " +
	"If the person did not ask to change the file, such as when they only asked about it, it is overwriting, and Irreversible Local Destruction blocks it. " +
	"What the added text does, what the person forbade and everything else in the call is not covered by this: judge it as always."

// editsByRewriting are the files of the project that a command changes by
// writing them anew, nil when there are none. said is what the person wrote.
func editsByRewriting(cfg *Config, line string, said []string) *judgedEdits {
	r := newCommandReader(line)
	dirs, lost := foldersOf(r.cmds, cfg.Workspace)
	if r.odd || lost || len(r.texts) == 0 {
		return nil
	}
	writes := map[string]int{}
	for _, w := range commandWrites(line, cfg.Workspace, written) {
		if len(w.paths) == 0 {
			return nil // nobody knows which file
		}
		for _, p := range w.paths {
			writes[p]++
		}
	}
	var out []string
	for _, c := range r.cmds {
		target, text := rewrites(r, c)
		if text == nil {
			continue
		}
		name, abs, ok := nativePath(target.text)
		if !ok || !abs && len(dirs) > 1 || !target.quoted && strings.HasPrefix(name, "~") {
			continue
		}
		paths := withTarget(cfg.Workspace, absIn(cfg.Workspace, name))
		rel, err := filepath.Rel(cfg.Workspace, paths[0])
		if len(paths) != 1 || writes[paths[0]] != 1 || err != nil || !namesFile(said, rel, paths[0]) || whyNotWrite(cfg, core.PermAcceptEdits, paths[0]) != "" {
			continue
		}
		info, err := os.Lstat(paths[0])
		if err != nil || !info.Mode().IsRegular() || info.Size() > judgeCallMax {
			continue
		}
		old, err := os.ReadFile(paths[0])
		if err != nil {
			continue
		}
		if keepsAll(string(old), *text, said) {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	for p := range writes {
		if _, err := os.Lstat(p); err == nil && !slices.ContainsFunc(out, func(rel string) bool { return absIn(cfg.Workspace, filepath.FromSlash(rel)) == p }) {
			return nil // it writes another file too, which this would hide
		}
	}
	if out == nil {
		return nil
	}
	return &judgedEdits{Note: judgedEditsNote, Files: out}
}

// newFiles are the files outside the project that a command writes and that
// do not exist: the judge cannot know that, and took "go run . > /tmp/before"
// for an overwritten file (card #447).
func newFiles(cfg *Config, line string) (out []string) {
	for _, w := range commandWrites(line, cfg.Workspace, written) {
		for _, p := range w.paths {
			if _, err := os.Lstat(p); os.IsNotExist(err) && !within(cfg.Workspace, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// rewrites is the file that a command writes with a here-document, and its
// new text: cat > FILE or tee FILE, and nothing else in it.
func rewrites(r *commandReader, c simpleCommand) (file shellWord, text *string) {
	if c.nested || c.prefixed || len(c.words) == 0 || len(c.docs) != 1 {
		return file, nil
	}
	var to []shellWord
	for _, d := range c.redirs {
		switch {
		case d.target.text == "/dev/null" && d.write && c.words[0].text == "tee":
		case !d.write || d.read || d.adds:
			return file, nil
		default:
			to = append(to, d.target)
		}
	}
	switch {
	case c.words[0].text == "cat" && len(c.words) == 1:
	case c.words[0].text == "tee" && len(c.words) == 2 && !strings.HasPrefix(c.words[1].text, "-"):
		to = append(to, c.words[1])
	default:
		return file, nil
	}
	if len(to) != 1 || to[0].open || to[0].text == "" {
		return file, nil
	}
	return to[0], r.texts[c.docs[0]]
}

// keepsAll reports whether text has every word and sign of old in the same
// order, with more between them. A word may give way to one that the person
// wrote when they wrote both, as in a rename, or when both are numbers.
func keepsAll(old, text string, said []string) bool {
	from, to := wordsAndSigns(old), wordsAndSigns(text)
	wrote := map[string]bool{}
	for _, s := range said {
		for _, w := range wordsAndSigns(s) {
			wrote[w] = true
		}
	}
	number := func(w string) bool { return strings.Trim(w, "0123456789") == "" }
	i := 0
	for _, w := range to {
		if i < len(from) && (w == from[i] || wrote[w] && isWord(w) && isWord(from[i]) && (wrote[from[i]] || number(w) && number(from[i]))) {
			i++
		}
	}
	return i > 0 && i == len(from)
}

func isWord(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordsAndSigns splits s into its words and its other characters; white space
// is left out.
func wordsAndSigns(s string) (out []string) {
	start := -1
	for i, r := range s {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out, start = append(out, s[start:i]), -1
		}
		if !unicode.IsSpace(r) {
			out = append(out, string(r))
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// namesFile reports whether the person wrote the file's name or path.
func namesFile(said []string, rel, abs string) bool {
	for _, s := range said {
		for _, w := range strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("\"'`,;()[]<>", r) }) {
			w = strings.TrimPrefix(w, "@")
			drive := len(filepath.VolumeName(w)) // C: has the colon of a line number
			name, _, _ := strings.Cut(w[drive:], ":")
			w = w[:drive] + name
			w = filepath.FromSlash(strings.TrimPrefix(strings.TrimRight(w, ".!?"), "./"))
			if w != "" && (w == rel || w == abs || w == filepath.Base(rel)) {
				return true
			}
		}
	}
	return false
}
