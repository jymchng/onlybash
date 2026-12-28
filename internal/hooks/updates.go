package hooks

import (
	"encoding/json"

	"github.com/jymchng/onlybash/internal/errs"
)

// Update is one entry of updatedPermissions, with which a PermissionRequest
// hook that allows a call also changes the permissions.
type Update struct {
	Type        string       `json:"type"`
	Rules       []UpdateRule `json:"rules"`
	Behavior    string       `json:"behavior"`
	Destination string       `json:"destination"`
	Mode        string       `json:"mode"`
	Directories []string     `json:"directories"`
}

// UpdateRule is a permission rule in two parts.
type UpdateRule struct {
	Tool    string `json:"toolName"`
	Content string `json:"ruleContent"`
}

// Text is the rule as settings have it.
func (r UpdateRule) Text() string {
	if r.Content == "" || r.Content == "*" {
		return r.Tool
	}
	return r.Tool + "(" + r.Content + ")"
}

// allowed reads what goes with a PermissionRequest hook's "allow".
func (a *answer) allowed(tool string, input, updates json.RawMessage) error {
	if input != nil {
		in, ok := ownInput(tool, input)
		if !ok {
			return errs.Errorf("decision.updatedInput must be an object")
		}
		a.input = in
	}
	if updates != nil {
		if err := json.Unmarshal(updates, &a.updates); err != nil {
			return errs.Errorf("decision.updatedPermissions: %w", err)
		}
	}
	return nil
}
