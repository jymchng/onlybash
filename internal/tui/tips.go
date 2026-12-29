package tui

// Tips of one's own under the working line (spinnerTipsOverride), beside the
// built-in ones or instead of them. The tip that was not shown for the longest
// time comes next. One with an ID can stay away for some conversations: when
// it was shown is kept beside the input history.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

type tipShow struct {
	list  []config.SpinnerTip // nil: only the built-in ones
	shown []int               // the turn of each in this conversation, 0 for none
	turns int
	log   *tipLog
}

// tipLog is tips.json: how many conversations there were, and in which one a
// tip was last shown.
type tipLog struct {
	Session int            `json:"session"`
	Shown   map[string]int `json:"shown"`
}

func (m *model) tipFile() string {
	if m.opts.HistoryFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(m.opts.HistoryFile), "tips.json")
}

// startExtras reads the settings that need more than a look: at the start, and
// again after a change in /config.
func (m *model) startExtras() {
	if err := m.aside.links.compile(m.opts.screen().FooterLinksRegexes); err != nil {
		m.toast, m.toastUntil = termtext.Printable(err.Error()), time.Now().Add(tipInterval)
	}
	m.startTips()
}

func (m *model) startTips() {
	t, set := &m.aside.tips, m.opts.screen().SpinnerTipsOverride
	list, err := set.List()
	if err != nil {
		m.toast, m.toastUntil = i18n.T("No tips from tipsFile: ")+m.errText(err, ""), time.Now().Add(tipInterval)
	}
	if len(list) == 0 {
		t.list, m.tip = nil, WorkingTips[0]
		return
	}
	if set.ExcludeDefault == nil || !*set.ExcludeDefault {
		for _, text := range WorkingTips {
			list = append(list, config.SpinnerTip{Text: text})
		}
	}
	t.list, t.shown = list, make([]int, len(list))
	if t.log == nil {
		t.log = &tipLog{}
		if data, err := os.ReadFile(m.tipFile()); err == nil {
			_ = json.Unmarshal(data, t.log)
		}
		if t.log.Shown == nil {
			t.log.Shown = map[string]int{}
		}
		t.log.Session++
		// Saved now, not only with the next tip that has an ID: else the count
		// stands still while such a tip stays away, and it never comes back.
		if slices.ContainsFunc(list, func(tip config.SpinnerTip) bool { return tip.ID != "" }) {
			m.saveTips()
		}
	}
	m.nextTip()
}

// nextTip shows another tip.
func (m *model) nextTip() {
	t := &m.aside.tips
	if t.list == nil {
		m.tip = nextRotating(m.tip, WorkingTips)
		return
	}
	at := -1
	for i := range t.list {
		if last := t.log.Shown[t.list[i].ID]; t.list[i].Cooldown > 0 && last > 0 && t.log.Session-last < t.list[i].Cooldown {
			continue
		}
		if at < 0 || t.before(i, at) {
			at = i
		}
	}
	if at < 0 {
		m.tip = "" // all of them stay away
		return
	}
	tip := &t.list[at]
	t.turns++
	t.shown[at] = t.turns
	if m.tip = tip.Text; tip.Label != "" {
		m.tip = tip.Label + ": " + tip.Text
	}
	if tip.ID != "" && t.log.Shown[tip.ID] != t.log.Session {
		t.log.Shown[tip.ID] = t.log.Session
		m.saveTips()
	}
}

// before reports whether tip i goes before tip j.
func (t *tipShow) before(i, j int) bool {
	if t.shown[i] != t.shown[j] {
		return t.shown[i] < t.shown[j]
	}
	a, b := &t.list[i], &t.list[j]
	if x, y := t.log.Shown[a.ID], t.log.Shown[b.ID]; x != y {
		return x < y
	}
	return a.Priority > b.Priority
}

// saveTips keeps the log. Without it a tip only comes back too early.
func (m *model) saveTips() {
	path := m.tipFile()
	if path == "" {
		return
	}
	if data, err := json.Marshal(m.aside.tips.log); err == nil {
		_ = disk.Replace(path, data, 0o600)
	}
}
