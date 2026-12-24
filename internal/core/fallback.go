package core

// SwitchedModel says that a fallback model answers (Claude Code's words).
func SwitchedModel(from, to string) string {
	return "Switched to " + to + " because " + from + " is not available. Your next message tries " + from + " first."
}
