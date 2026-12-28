//go:build !windows

package daemon

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/jymchng/onlybash/internal/errs"
)

// notMine is the error for a file of OnlyBash's that belongs to another user and
// that this one, uid, cannot use, or nil. `sudo onlybash` leaves such files.
func (m Manager) notMine(uid int) error {
	for _, name := range []string{"", "daemon", "daemon/state.json", "daemon/control.key", "daemon/stderr", "daemon.log", "sessions", "snapshots"} {
		p := filepath.Join(m.Home, name)
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) == uid || syscall.Access(p, 6) == nil { // to read and to write
			continue
		}
		owner := strconv.Itoa(int(st.Uid))
		if u, err := user.LookupId(owner); err == nil {
			owner = u.Username
		}
		return errs.Errorf("OnlyBash cannot start: %s belongs to %s, as after `sudo onlybash`. Make the files yours again: sudo chown -R %d %q", p, owner, uid, m.Home)
	}
	return nil
}
