package core

// Spending is what replies of one model cost in one project on one day
// (PRD-078). It outlives the conversation it was spent in.
type Spending struct {
	Day     string `json:"day"`     // 2026-12-23, where the server runs
	Project string `json:"project"` // a folder; "" when there was none
	Model   string `json:"model"`
	// Provider is whose model it was; "" for what was spent before this was
	// kept.
	Provider string `json:"provider,omitempty"`
	// Session is the conversation, subagents' replies included; "" in a sum
	// over all of them, and for what was spent before this was kept.
	Session          string  `json:"session,omitempty"`
	InputTokens      int64   `json:"in,omitempty"` // not from the provider's cache
	OutputTokens     int64   `json:"out,omitempty"`
	CacheReadTokens  int64   `json:"cache_read,omitempty"`
	CacheWriteTokens int64   `json:"cache_write,omitempty"`
	CostUSD          float64 `json:"usd,omitempty"`
	// UnpricedTokens are those of replies whose model had no known price:
	// CostUSD does not cover them.
	UnpricedTokens int64 `json:"unpriced,omitempty"`
	// WebSearches are those the provider made and charged. They are in
	// CostUSD and are not kept: only the end of a turn tells them.
	WebSearches int64 `json:"-"`
}

// Tokens is every token, read from the cache or not.
func (s Spending) Tokens() int64 {
	return s.InputTokens + s.OutputTokens + s.CacheReadTokens + s.CacheWriteTokens
}

// Add adds o's amounts to s.
//
//go:noinline
func (s *Spending) Add(o Spending) {
	s.InputTokens += o.InputTokens
	s.OutputTokens += o.OutputTokens
	s.CacheReadTokens += o.CacheReadTokens
	s.CacheWriteTokens += o.CacheWriteTokens
	s.CostUSD += o.CostUSD
	s.UnpricedTokens += o.UnpricedTokens
	s.WebSearches += o.WebSearches
}

// Group is s as a line of a report. Its cost is nil when nothing had a price.
//
//go:noinline
func (s Spending) Group(name string) SpendingGroup {
	g := SpendingGroup{Name: name, Tokens: s.Tokens(), InputTokens: s.InputTokens, OutputTokens: s.OutputTokens,
		CacheReadTokens: s.CacheReadTokens, CacheWriteTokens: s.CacheWriteTokens, UnpricedTokens: s.UnpricedTokens, WebSearches: s.WebSearches}
	if g.UnpricedTokens < g.Tokens || g.Tokens == 0 {
		g.CostUSD = &s.CostUSD
	}
	return g
}

// TaskSpending is what an ended task cost.
type TaskSpending struct {
	SpendingGroup
	// OthersUSD, of a conversation's turn, is what subagents, /compact and
	// goal checks cost since the turn before it ended.
	OthersUSD float64 `json:"others_usd,omitempty"`
}

// SpendingReport is the answer of GET /v1/spending.
type SpendingReport struct {
	Days      int             `json:"days"` // 0: all
	From      string          `json:"from"` // both days included; "" for all
	To        string          `json:"to"`
	Total     SpendingGroup   `json:"total"`
	ByDay     []SpendingGroup `json:"by_day"`     // newest first; months for all days
	ByProject []SpendingGroup `json:"by_project"` // most expensive first
	// ByModel has a line for each model of each provider: the same model can
	// have another price at another provider.
	ByModel []SpendingGroup `json:"by_model"`
	// Project is the only one counted; "" for all.
	Project string `json:"project,omitempty"`
	// Conversation is the only one counted, on all days; then there is only
	// Total. "" for all.
	Conversation string `json:"conversation,omitempty"`
	// ByConversation has the most expensive ones, MaxConversations at most.
	ByConversation []ConversationSpending `json:"by_conversation"`
	// Activity has every day with a reply, the oldest first, whatever Days
	// says. Nil: it was not asked for, or the server does not know it.
	Activity []DayTokens `json:"activity,omitzero"`
}

// DayTokens is a day on which models replied, and all their tokens.
type DayTokens struct {
	Day    string `json:"day"`
	Tokens int64  `json:"tokens"`
}

// MaxConversations is how many conversations a report lists.
const MaxConversations = 10

// ConversationSpending is one conversation in a report. Its Name is the title,
// or else the first words of its first prompt.
type ConversationSpending struct {
	SessionID string `json:"session_id"`
	Project   string `json:"project"`
	Deleted   bool   `json:"deleted,omitempty"`
	SpendingGroup
}

// SpendingGroup is one line of a report.
type SpendingGroup struct {
	Name string `json:"name,omitempty"`
	// Provider is set in a report's by_model, when known.
	Provider         string `json:"provider,omitempty"`
	Tokens           int64  `json:"tokens"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	// CostUSD is nil when no reply had a known price. With UnpricedTokens
	// it is only a part of what was spent.
	CostUSD        *float64 `json:"cost_usd"`
	UnpricedTokens int64    `json:"unpriced_tokens"`
	// WebSearches are the provider's own, in the spending of a turn.
	WebSearches int64 `json:"web_searches,omitempty"`
	// ContextWindow is the model's, in the last event of a turn, when known.
	ContextWindow int `json:"context_window,omitempty"`
	// MaxOutputTokens is how long a reply can be, there too.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
}
