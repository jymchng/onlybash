package tui

import (
	"context"

	"github.com/jymchng/onlybash/internal/client"
)

// rewindPrompts fetches what /rewind can go back to: the whole conversation
// with what was said before a summary, where its prompts are, and what their
// turns changed. An older server knows only the conversation as it is now,
// and one older still nothing about files: then info is nil.
func rewindPrompts(ctx context.Context, c *client.Client, id string) (entries []map[string]any, prompts []int, info *client.RewindInfo, err error) {
	info, err = c.WholeRewind(ctx, id)
	if err == nil && len(info.Entries) > 0 {
		entries, prompts = promptsOf(info.Entries)
	} else if entries, prompts, err = transcriptPrompts(ctx, c, id); err != nil {
		return nil, nil, nil, err
	}
	if info != nil && len(info.Prompts) != len(prompts) {
		info = nil
	}
	return entries, prompts, info, nil
}

// cutBefore ends the conversation before prompt n of rewindPrompts, and gives
// back what is left of it. before is what an older server is given.
func cutBefore(ctx context.Context, c *client.Client, id string, info *client.RewindInfo, n int, before []map[string]any) ([]map[string]any, error) {
	if info == nil || len(info.Entries) == 0 {
		return before, c.PutTranscript(ctx, id, map[string]any{"entries": before})
	}
	if _, err := c.Rewind(ctx, id, client.RewindRequest{Scope: "conversation", TaskID: info.Prompts[n-1].TaskID, Prompt: n}); err != nil {
		return nil, err
	}
	entries, _, err := transcriptPrompts(ctx, c, id)
	return entries, err
}
