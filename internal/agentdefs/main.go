package agentdefs

import "github.com/jymchng/onlybash/internal/core"

// MainRequest is the body of POST /v1/agent-definitions/main: the agent,
// and what the conversation would run with otherwise.
type MainRequest struct {
	Name           string              `json:"name"`
	Metadata       map[string]string   `json:"metadata"` // of its tasks
	Model          string              `json:"model"`
	Provider       string              `json:"provider"`
	PermissionMode core.PermissionMode `json:"permission_mode"`
}

// Main is the answer: what the client starts the conversation with.
// Empty fields leave it as it is.
type Main struct {
	Name           string              `json:"name"`
	Path           string              `json:"path,omitempty"`
	Model          string              `json:"model,omitempty"`
	Provider       string              `json:"provider,omitempty"`
	Effort         string              `json:"effort,omitempty"`
	PermissionMode core.PermissionMode `json:"permission_mode,omitempty"`
	InitialPrompt  string              `json:"initial_prompt,omitempty"`
	Warnings       []string            `json:"warnings,omitempty"`
}
