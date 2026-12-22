package core

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// ID prefix constants. IDs are opaque to clients; only the prefix is meaningful.
const (
	PrefixAgent       = "agt_"
	PrefixSession     = "ses_"
	PrefixTask        = "tsk_"
	PrefixCheckpoint  = "ckpt_"
	PrefixMessage     = "msg_"
	PrefixArtifact    = "art_"
	PrefixApproval    = "apr_"
	PrefixEvent       = "evt_"
	PrefixWorkflowRun = "wfr_"
	PrefixGoal        = "gol_"
	PrefixSchedule    = "sch_"
)

// NewID returns a prefixed, lexicographically sortable random identifier.
// Format: <prefix><unix-millis base36><random hex>.
func NewID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is unrecoverable for identity generation.
		panic("core: crypto/rand unavailable: " + err.Error())
	}
	ts := time.Now().UTC().UnixMilli()
	return prefix + base36(ts) + hex.EncodeToString(b[:])
}

func base36(n int64) string {
	if n == 0 {
		return "0"
	}
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	var buf [13]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = digits[n%36]
		n /= 36
	}
	return string(buf[i:])
}

// Now returns the canonical UTC timestamp used across the system.
func Now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }
