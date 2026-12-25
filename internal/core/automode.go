package core

// AutoModeDefaults in a list of AutoModeRules stands for the built-in entries.
const AutoModeDefaults = "$defaults"

// AutoModeRules is the setting autoMode: what auto mode's judge goes by, in
// plain words. A nil list is the built-in one.
type AutoModeRules struct {
	// Environment says what is trusted and what is sensitive.
	Environment []string `json:"environment,omitempty"`
	// Allow are exceptions to SoftDeny.
	Allow []string `json:"allow,omitempty"`
	// SoftDeny is blocked unless the person asked for exactly it.
	SoftDeny []string `json:"soft_deny,omitempty"`
	// HardDeny is always blocked.
	HardDeny []string `json:"hard_deny,omitempty"`
	// ClassifyAllShell sends every command to the judge, whatever the allow
	// rules say.
	ClassifyAllShell bool `json:"classifyAllShell,omitempty"`
}

// Add appends the entries of o.
//
//go:noinline
func (r *AutoModeRules) Add(o *AutoModeRules) {
	if o == nil {
		return
	}
	r.Environment = append(r.Environment, o.Environment...)
	r.Allow = append(r.Allow, o.Allow...)
	r.SoftDeny = append(r.SoftDeny, o.SoftDeny...)
	r.HardDeny = append(r.HardDeny, o.HardDeny...)
	r.ClassifyAllShell = r.ClassifyAllShell || o.ClassifyAllShell
}
