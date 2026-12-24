package core

// SwitchedModel says that a fallback model answers (Claude Code's words), and
// whether from is rate limited or not available.
func SwitchedModel(from, to string, limited bool) string {
	why := "not available"
	if limited {
		why = "rate limited"
	}
	return "Switched to " + to + " because " + from + " is " + why + ". Your next message tries " + from + " first."
}
