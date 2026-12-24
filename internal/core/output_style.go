package core

// OutputStyle is what the model is told about its answers
// (docs/output-styles.md). It is only text.
type OutputStyle struct {
	Name        string `json:"name"`
	Description string `json:"-"`
	Prompt      string `json:"prompt"` // "" for the default style
	// KeepCoding keeps the instructions for software engineering beside it.
	KeepCoding bool `json:"keep_coding"`
}

// MetaOutputStyle is the task metadata with the style of --settings.
const MetaOutputStyle = "output_style"
