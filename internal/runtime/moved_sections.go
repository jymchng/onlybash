package runtime

// --exclude-dynamic-system-prompt-sections, after Claude Code's documentation:
// what belongs to a person, a folder or a computer leaves the system prompt and
// goes into the first message, so that many people's runs share one system
// prompt and with it the provider's cache. As with the output style, a
// conversation keeps how it began.

import (
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/model"
)

// MovedSectionsKey ("true") is the task metadata of the flag.
const MovedSectionsKey = "exclude_dynamic_system_prompt_sections"

// movedFile stands beside the transcript of a conversation begun with it.
const movedFile = "moved-sections"

// openMoved finds whether this conversation has its sections moved. It does
// nothing for a system prompt of one's own.
func (st *runState) openMoved() {
	path := filepath.Join(filepath.Dir(st.tr.Path()), movedFile)
	task := st.cfg.Task
	if st.tr.Len() == 0 {
		if task == nil || task.Metadata[MovedSectionsKey] != "true" || ownPrompt(st.cfg) {
			_ = os.Remove(path)
		} else {
			st.moved = true
			_ = os.WriteFile(path, nil, 0o600)
		}
		return
	}
	_, err := os.Stat(path)
	st.moved = err == nil && !ownPrompt(st.cfg)
}

// withFirst puts the moved sections before the first of msgs. They are
// rendered anew for each request, as the system prompt is.
func (st *runState) withFirst(msgs []model.Message) []model.Message {
	if st.first == "" {
		return msgs
	}
	text := "<system-reminder>\nAbout this computer, this folder and this person. It belongs to the system prompt and has the same weight.\n" + st.first + "</system-reminder>"
	for i := range msgs {
		if msgs[i].Role == model.RoleUser {
			if msgs[i].Content != "" {
				text += "\n\n" + msgs[i].Content
			}
			msgs[i].Content = text
			return msgs
		}
	}
	return append([]model.Message{{Role: model.RoleUser, Content: text}}, msgs...)
}
