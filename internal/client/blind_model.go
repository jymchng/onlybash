package client

import (
	"context"
	"slices"
	"time"
)

// BlindModel is the conversation's model when it is known to take no
// pictures, else "". Not knowing is no reason to hold a prompt back: a
// refusal is handled when it comes (PRD-073, section 5).
func (c *Client) BlindModel(ctx context.Context, session, agent string) string {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	provider, name := c.ConversationModel(ctx, session, agent)
	cat, err := c.FindModels(ctx, "off")
	if err != nil {
		return ""
	}
	if provider == "" {
		provider = cat.Provider
	}
	if name == "" && provider == cat.Provider {
		name = cat.Model
	}
	for _, p := range cat.Providers {
		if p.Name == provider && slices.Contains(p.NoVision, name) {
			return name
		}
	}
	return ""
}

// ConversationModel is the model the next turn runs on, as the server says.
func (c *Client) ConversationModel(ctx context.Context, session, agent string) (provider, name string) {
	if session != "" {
		if s, err := c.GetSession(ctx, session); err == nil {
			provider, name = s.Provider, s.Model
		}
	}
	if name == "" && agent != "" {
		if ag, err := c.GetAgent(ctx, agent); err == nil {
			provider, name = ag.Provider, ag.Model
		}
	}
	return provider, name
}
