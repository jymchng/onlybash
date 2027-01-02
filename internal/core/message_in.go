package core

import (
	"encoding/json"
	"slices"
)

// MessageIn reports whether a turn with these events has taken the message id
// from its inbox ("user.message"), and whether a hook kept it from the model.
func MessageIn(events []*Event, id string) (read, blocked bool) {
	for _, ev := range events {
		if ev.Type != "user.message" {
			continue
		}
		var got struct {
			IDs     []string `json:"ids"`
			Blocked bool     `json:"blocked"`
		}
		b, _ := json.Marshal(ev.Data)
		if json.Unmarshal(b, &got) == nil && slices.Contains(got.IDs, id) {
			return true, got.Blocked
		}
	}
	return false, false
}
