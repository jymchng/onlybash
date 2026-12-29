package tui

// A changed keybindings.json counts at the next key, as in Claude Code: no
// restart and no command.

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/jymchng/onlybash/internal/i18n"
)

const keysLookEvery = time.Second

// keysFile is keybindings.json as it was read last.
type keysFile struct {
	watched bool // not in safe mode
	mod     time.Time
	size    int64
	looked  time.Time
}

// changed looks at the file and reports whether it is another one than before.
func (k *keysFile) changed() bool {
	was := *k
	k.mod, k.size, k.looked = time.Time{}, -1, time.Now()
	if fi, err := os.Stat(keybindingsPath()); err == nil {
		k.mod, k.size = fi.ModTime(), fi.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		k.mod, k.size = was.mod, was.size // it cannot be told
	}
	return !k.mod.Equal(was.mod) || k.size != was.size
}

// freshKeys takes over a changed keybindings.json. While it has a mistake, the
// keys from before stay.
func (m *model) freshKeys() {
	k := &m.aside.keys
	if !k.watched || time.Since(k.looked) < keysLookEvery || !k.changed() {
		return
	}
	f, err := readKeybindings()
	if err != nil {
		m.say(i18n.T("The keys stay as they were: ") + m.errText(err, "/keybindings"))
		return
	}
	m.keymap = f.keys
	text := i18n.T("keybindings.json changed and counts now")
	if n := len(f.not); n > 0 {
		text = i18n.F("%s; %d without effect: /keybindings", text, n)
	}
	m.say(text)
}
