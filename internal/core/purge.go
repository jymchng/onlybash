package core

import "time"

// EveryProject stands for a path: all that is kept about any project.
const EveryProject = "*"

// PurgePlan is what OnlyBash keeps about one project on this computer
// (`onlybash purge`).
type PurgePlan struct {
	// Path is the project's folder, links resolved. The folders below it
	// count too. EveryProject for all of them.
	Path string `json:"path"`
	// Running are the sessions of the project in which something runs or that
	// are open in a terminal. While there is one, nothing is deleted.
	Running []PurgeItem `json:"running"`
	// Items are what goes, or what was asked to go after a deletion.
	Items []PurgeItem `json:"items"`
	// Stays says what is not deleted, one sentence each.
	Stays []string `json:"stays"`
}

// PurgeItem is one thing in a PurgePlan.
type PurgeItem struct {
	_ [0]func()
	// ID names it in a request to delete: a session, a folder or a file.
	ID string `json:"id"`
	// Kind is conversation, memory, prompts, trust or hooks.
	Kind string `json:"kind"`
	// What says what it is: how a conversation begins, or what is in a file.
	What string `json:"what,omitempty"`
	// Dir is the folder a conversation is about, when it is not the project's
	// itself.
	Dir      string    `json:"dir,omitempty"`
	LastUsed time.Time `json:"last_used,omitzero"`
	// Problem says why it cannot be deleted, or is not deleted; in Running,
	// what runs.
	Problem string `json:"problem,omitempty"`
}
