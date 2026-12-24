package runtime

// The output style (docs/output-styles.md). The style a conversation starts
// with is part of its system prompt. That prompt must not change afterwards,
// or the provider's prompt cache is lost, so another style chosen later comes
// as a notice at the start of the next prompt, as in Claude Code. The
// transcript entry with the notice is marked: when a rewind or a compaction
// takes it away, the notice is given again.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/core"
)

// styleID stands for exactly this style.
func styleID(s *core.OutputStyle) string {
	data, _ := json.Marshal(s)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// styleText is the style's instructions.
func styleText(s *core.OutputStyle) string {
	return "The user chose the output style \"" + s.Name + "\". It says how to answer, and goes before \"Tone and style\" where the two differ. It grants no permission and no tool.\n\n" + s.Prompt
}

func keepsCoding(s *core.OutputStyle) bool { return s.Prompt == "" || s.KeepCoding }

const styleFile = "output-style.json"

func (st *runState) stylePath() string {
	return filepath.Join(filepath.Dir(st.tr.Path()), styleFile)
}

// setStyle makes s the style in the system prompt, for good.
func (st *runState) setStyle(s *core.OutputStyle) {
	st.style = *s
	if data, _ := json.Marshal(s); s.Prompt == "" || os.WriteFile(st.stylePath(), data, 0o600) != nil {
		_ = os.Remove(st.stylePath())
	}
}

// openStyle finds the style in the conversation's system prompt and returns
// the notice about another one that applies from now on, or "".
func (st *runState) openStyle() (notice string) {
	want := st.cfg.OutputStyle
	if st.tr.Len() == 0 {
		if want == nil {
			want = &core.OutputStyle{}
		}
		st.setStyle(want)
		return ""
	}
	if data, err := os.ReadFile(st.stylePath()); err == nil {
		_ = json.Unmarshal(data, &st.style)
	}
	if want == nil {
		return ""
	}
	id := styleID(want)
	if last := st.tr.lastStyle(); last == id || last == "" && (styleID(&st.style) == id || st.style.Prompt+want.Prompt == "") {
		return ""
	}
	st.styleMark = id
	if want.Prompt != "" {
		notice = styleText(want)
	}
	notice += "\nFrom now on, instructions of an earlier output style no longer apply.\n"
	switch {
	case !keepsCoding(want):
		notice += "The section \"Doing tasks\" of the system prompt does not apply either.\n"
	case keepsCoding(&st.style): // an earlier notice may have said it does not
		notice += "The section \"Doing tasks\" of the system prompt applies.\n"
	default:
		notice += promptDoingTasks
	}
	return "<system-reminder>\n" + notice + "</system-reminder>\n\n"
}

// lastStyle is the mark of the newest entry that has one.
func (t *Transcript) lastStyle() (id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.entries {
		if s := t.entries[i].Style; s != "" {
			id = s
		}
	}
	return id
}
