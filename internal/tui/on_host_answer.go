package tui

import (
	"context"
	"errors"
	"net/http"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// answerSilentMsg reports an answer to a question that a host did not confirm.
type answerSilentMsg struct {
	turn, tries int
	declined    bool
	err         error
	call        func(context.Context) error
}

// sendAnswer sends the answer to a question. On another computer it is sent
// again until the host confirms it: a question takes one answer, so the second
// changes nothing. Without that it was called lost although it had arrived, or
// it was lost and the turn waited there for good.
func (m *model) sendAnswer(declined bool, call func(context.Context) error) tea.Cmd {
	return sendAnswer(answerSilentMsg{turn: m.turn, declined: declined, call: call}, m.host() != "")
}

func sendAnswer(a answerSilentMsg, again bool) tea.Cmd {
	return func() tea.Msg {
		if a.tries > 0 {
			time.Sleep(hostRetryPause(a.tries))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := a.call(ctx)
		var ae *client.APIError
		switch {
		case again && client.Unanswered(err):
			a.err = err
			a.tries++
			return a
		case a.tries > 0 && errors.As(err, &ae) && ae.Status == http.StatusConflict:
			err = nil // an earlier one arrived
		}
		return questionAnsweredMsg{declined: a.declined, err: err}
	}
}

// answerSilent sends the answer again while its turn runs: after esc a yes
// must not reach the question any more.
func (m *model) answerSilent(a answerSilentMsg) tea.Cmd {
	if !m.running || a.turn != m.turn {
		return nil
	}
	m.showHostWait(a.err, waitAnswer)
	return sendAnswer(a, true)
}
