package model

// Tokens kept in the cache for an hour cost more to write than those kept for
// five minutes. Anthropic's API says how many of each there were, and some
// gateways to it do.

// cacheLives splits the tokens written to the cache by how long they are kept.
type cacheLives struct {
	Hour int64 `json:"ephemeral_1h_input_tokens"`
}

// cacheCreation is embedded in the usage objects that can have the split.
type cacheCreation struct {
	Creation *cacheLives `json:"cache_creation"`
}

// hourOf is how many of the tokens written are kept for an hour. Where the
// answer does not say it, asked decides: whether the request wanted an hour.
func (c cacheCreation) hourOf(written int64, asked bool) int64 {
	switch {
	case c.Creation != nil:
		return max(0, min(c.Creation.Hour, written))
	case asked:
		return written
	}
	return 0
}
