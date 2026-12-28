//go:build unix

package server

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #469: a background command ends with the daemon. The model, which waits
// to be told of its end, asked for its output and got "no shell in this session".
func TestLostBackgroundCommandIsReported(t *testing.T) {
	dir := t.TempDir()
	first := model.NewFake([]model.FakeTurn{{ToolCalls: []model.ToolCall{
		{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 60","description":"Wait a minute","run_in_background":true}`}}}, {Text: "it runs"}, {Text: "yes"}})
	srv := crashServer(t, dir, first, nil)
	crashSeed(t, srv)
	wantNoNotice(t, crashTurn(t, srv, first, "tsk_1"))
	if got := crashTurn(t, srv, first, "tsk_2"); strings.Contains(got, "did not finish") {
		t.Fatalf("it runs, and yet:\n%s", got)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	p := answers(2)
	srv = crashServer(t, dir, p, nil)
	wantIn(t, crashTurn(t, srv, p, "tsk_3"), `Background command "Wait a minute" (shell sh_`, "did not finish: the OnlyBash daemon ended while it ran", "continue")
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	p = answers(1)
	if got := crashTurn(t, crashServer(t, dir, p, nil), p, "tsk_4"); strings.Contains(got, "did not finish") {
		t.Errorf("told twice:\n%s", got)
	}
}
