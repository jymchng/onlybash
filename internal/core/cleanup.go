package core

import "time"

// CleanupPlan is what the next cleanup deletes (setting cleanupPeriodDays).
type CleanupPlan struct {
	// Days is the setting; 0 means that nothing is ever deleted.
	Days int `json:"days"`
	// Waiting says why nothing is deleted at the moment.
	Waiting string `json:"waiting,omitempty"`
	// Before is the date: what was last used earlier goes.
	Before time.Time `json:"before,omitzero"`
	// Sessions go, Kept are as old and stay, each for its Reason.
	Sessions []CleanupSession `json:"sessions"`
	Kept     []CleanupSession `json:"kept"`
	// Prompts counts the entries of the prompt history that go.
	Prompts int `json:"prompts"`
}

// CleanupSession is a conversation in a CleanupPlan.
type CleanupSession struct {
	ID       string    `json:"session_id"`
	Name     string    `json:"name,omitempty"` // the title, or how its first prompt begins
	LastUsed time.Time `json:"last_used"`
	Reason   string    `json:"reason,omitempty"`
}
