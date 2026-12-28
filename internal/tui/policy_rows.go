package tui

// What /status says of a request that fails and of budgets: the tries, the
// models that take over and the limit of the conversation.

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/termtext"
)

// retriesMsg is the server's answer; nil from one that does not say.
type retriesMsg struct{ retries *client.Retries }

// fetchRetries asks the server: the environment that counts is its own.
func (m *model) fetchRetries() tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		info, err := c.RuntimeInfo(ctx)
		if err != nil {
			return retriesMsg{}
		}
		return retriesMsg{info.Retries}
	}
}

func (m *model) policyRows() [][2]string {
	var rows [][2]string
	if r := m.info; r != nil && r.retries != nil {
		rows = append(rows, [2]string{"Retries", retriesText(r.retries)})
	}
	if m.opts.RemoteServer { // its settings are not here
		return rows
	}
	st, err := config.LoadSettings()
	if err != nil {
		return rows // the Config tab says it
	}
	chain, from := st.FallbackChain(m.opts.FallbackModel), " · --fallback-model"
	if m.opts.FallbackModel == "" {
		from = " · setting fallbackModel"
	}
	text := "none · setting fallbackModel"
	if len(chain) > 0 {
		text = termtext.Printable(strings.Join(chain, ", then ")) + from
	}
	rows = append(rows, [2]string{"Fallback models", text})
	budget := "none · setting defaultSessionBudgetUsd"
	if usd := st.DefaultSessionBudgetUSD; usd > 0 {
		budget = fmt.Sprintf("$%.2f for each conversation · setting defaultSessionBudgetUsd", usd)
	}
	return append(rows, [2]string{"Budget", budget})
}

func retriesText(r *client.Retries) string {
	if r.Requests <= 0 {
		return "none"
	}
	return fmt.Sprintf("%d of a refused request, %d of a broken answer · at most %s of waiting", r.Requests, r.Streams,
		shortDuration(time.Duration(r.MaxWaitMS)*time.Millisecond))
}

// eventNumber is a number of an event, which came as JSON or from this process.
func eventNumber(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	}
	return 0
}
