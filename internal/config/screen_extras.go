package config

// Settings of the screen that hold more than a value: tips of one's own and
// links in the footer, with Claude Code's names.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// FooterLink is one entry of footerLinksRegexes: text of a turn that matches
// Pattern becomes a link in the footer. {name} in URL and Label stands for the
// pattern's group of that name.
type FooterLink struct {
	Type    string `json:"type,omitempty"` // "regex"
	Pattern string `json:"pattern"`
	URL     string `json:"url"`
	Label   string `json:"label,omitempty"`
}

// SpinnerTips are tips of one's own for the working line.
type SpinnerTips struct {
	// Tips are texts, or objects as SpinnerTip.
	Tips           []json.RawMessage `json:"tips,omitempty"`
	TipsFile       string            `json:"tipsFile,omitempty"`
	Label          string            `json:"label,omitempty"`
	ExcludeDefault *bool             `json:"excludeDefault,omitempty"`

	fromProject bool
	project     []json.RawMessage // merged from the files of a project
}

// SpinnerTip is a tip as it is shown.
type SpinnerTip struct {
	ID       string `json:"id"` // "" for a plain text
	Text     string `json:"text"`
	Cooldown int    `json:"cooldownSessions"`
	Priority int    `json:"priority"`
	Label    string `json:"-"`
}

const (
	tipsMost     = 200
	tipsFileMost = 256 << 10
	builtinLabel = "Tip"
)

// texts is what a project's file may add: plain texts, under the usual label.
func (t *SpinnerTips) texts() *SpinnerTips {
	if t == nil {
		return nil
	}
	only := slices.DeleteFunc(slices.Clone(t.Tips), func(raw json.RawMessage) bool { return !bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) })
	if len(only) == 0 {
		return nil
	}
	return &SpinnerTips{Tips: only, fromProject: true}
}

// with is t with the tips of the next file added. The rest is taken from the
// last file that says it.
func (t *SpinnerTips) with(o *SpinnerTips) *SpinnerTips {
	if o == nil {
		return t
	}
	var sum SpinnerTips
	if t != nil {
		sum = *t
		sum.Tips, sum.project = slices.Clip(sum.Tips), slices.Clip(sum.project)
	}
	if o.fromProject {
		sum.project = append(sum.project, o.Tips...)
		return &sum
	}
	sum.Tips = append(sum.Tips, o.Tips...)
	if o.TipsFile != "" {
		sum.TipsFile = o.TipsFile
	}
	if o.Label != "" {
		sum.Label = o.Label
	}
	if o.ExcludeDefault != nil {
		sum.ExcludeDefault = o.ExcludeDefault
	}
	return &sum
}

// List reads the tips, those of tipsFile too. What is no tip is left out; err
// says why the file has none.
func (t *SpinnerTips) List() (tips []SpinnerTip, err error) {
	if t == nil {
		return nil, nil
	}
	label := cutRunes(oneLine(t.Label), 40)
	if label == "" {
		label = builtinLabel
	}
	ids := map[string]bool{}
	add := func(raws []json.RawMessage, label string) {
		for _, raw := range raws {
			if tip, ok := readTip(raw); ok && len(tips) < tipsMost && (tip.ID == "" || !ids[tip.ID]) {
				ids[tip.ID] = true
				tip.Label = label
				tips = append(tips, tip)
			}
		}
	}
	add(t.Tips, label)
	if t.TipsFile != "" {
		var raws []json.RawMessage
		if raws, err = readTipsFile(t.TipsFile); err == nil {
			add(raws, label)
		}
	}
	add(t.project, builtinLabel)
	return tips, err
}

func readTip(raw json.RawMessage) (tip SpinnerTip, ok bool) {
	if json.Unmarshal(raw, &tip.Text) != nil {
		tip = SpinnerTip{}
		if json.Unmarshal(raw, &tip) != nil || tip.ID == "" || len(tip.ID) > 64 ||
			strings.Trim(tip.ID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") != "" ||
			tip.Cooldown < 0 || tip.Cooldown > 1000 || tip.Priority < -10 || tip.Priority > 10 {
			return tip, false
		}
	}
	tip.Text = oneLine(tip.Text)
	return tip, tip.Text != "" && len([]rune(tip.Text)) <= 500
}

func readTipsFile(name string) ([]json.RawMessage, error) {
	path := name
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return nil, errs.Errorf("spinnerTipsOverride.tipsFile must be an absolute path or begin with ~/")
	}
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, errs.Errorf("%s is not a file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, tipsFileMost+1))
	if err != nil {
		return nil, err
	}
	if len(data) > tipsFileMost {
		return nil, errs.Errorf("%s is larger than 256 KB", path)
	}
	var list []json.RawMessage
	if json.Unmarshal(data, &list) == nil {
		return list, nil
	}
	var doc struct {
		Tips []json.RawMessage `json:"tips"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errs.Errorf("read %s: %w", path, err)
	}
	return doc.Tips, nil
}

// oneLine is text without what steers a terminal, on one line.
func oneLine(s string) string {
	return termtext.Printable(strings.Join(strings.Fields(ansi.Strip(s)), " "))
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// onlyOwnScreen takes out of a project's file what only the person's own
// settings may say about the screen.
func (s *Settings) onlyOwnScreen(path string) {
	const why = "put it into your own settings: a file in the project cannot set it"
	if s.FooterLinksRegexes != nil {
		s.FooterLinksRegexes = nil
		s.drop(path, why, "footerLinksRegexes")
	}
	if s.Spellcheck != nil {
		s.Spellcheck = nil
		s.drop(path, why, "spellcheck")
	}
	if s.InterfaceLanguage != "" {
		s.InterfaceLanguage = ""
		s.drop(path, why, "interfaceLanguage")
	}
	if s.ExternalEditorContext != nil {
		s.ExternalEditorContext = nil
		s.drop(path, why, "externalEditorContext")
	}
	if t := s.SpinnerTipsOverride; t != nil && !t.fromProject {
		s.SpinnerTipsOverride = t.texts()
		if s.SpinnerTipsOverride == nil || len(s.SpinnerTipsOverride.Tips) != len(t.Tips) || t.TipsFile+t.Label != "" || t.ExcludeDefault != nil {
			s.drop(path, "a file in the project can only add plain texts to the tips", "spinnerTipsOverride")
		}
	}
}
