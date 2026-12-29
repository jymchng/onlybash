package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// /usage added up what the terminal saw being paid: not the last reply of an
// agent, nor /btw, /recap and the title. The server knows all of it.
func TestConversationCost(t *testing.T) {
	sum, asked := "", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/v1/spending" || r.URL.Query().Get("conversation") != "ses_1" {
			t.Errorf("asked %s", r.URL)
		}
		fmt.Fprintf(w, `{"conversation":"ses_1","total":%s}`, sum)
	}))
	defer srv.Close()
	m := newModel(plainOpts())
	m.launched = time.Now().Add(-time.Minute)
	if m.paidDue() != nil {
		t.Error("asks without a conversation")
	}
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_1"
	settle := func() {
		t.Helper()
		for m.paidDue() != nil {
			t.Fatal("the test takes the request itself")
		}
	}
	load := func() {
		t.Helper()
		cmd := m.paidDue()
		if cmd == nil {
			t.Fatal("nothing asked")
		}
		settle() // one at a time
		m.applyPaid(cmd().(paidMsg))
		settle() // and nothing new since
	}
	m.sessCost, m.sessTurns, m.sessTokens = 0.02, 1, 900
	if got := sessionCostText(&m); got != "$0.0200" {
		t.Errorf("before the answer %q", got)
	}
	if got := sessionTokensText(&m); got != "900 tokens without the prompt cache" {
		t.Errorf("before the answer %q", got)
	}
	sum = `{"tokens":12000,"input_tokens":1500,"output_tokens":500,"cost_usd":0.05}`
	load()
	if got := sessionCostText(&m); got != "$0.0500" {
		t.Errorf("%q", got)
	}
	if got := sessionTokensText(&m); got != "12.0k tokens · 2.0k without the prompt cache" {
		t.Errorf("%q", got)
	}
	m.sessCost += 0.01 // a turn ended, and the server has not been asked yet
	if usd, _ := conversationCost(&m); usd < 0.0599 || usd > 0.0601 {
		t.Errorf("with the newest turn %v", usd)
	}
	sum = `{"tokens":13000,"cost_usd":0.07,"unpriced_tokens":1000}`
	load()
	if got := sessionCostText(&m); got != "$0.0700 · without 1.0k tokens that have no price" {
		t.Errorf("%q", got)
	}
	m.Update(sideAnswerMsg{command: "/recap", text: "all is well"}) // its cost is known to the server only
	if m.aside.paid.asides != 1 {
		t.Error("/recap is not asked for")
	}
	m.sessionID, m.sessCost = "ses_2", 0 // /clear, and a new one
	if got := sessionCostText(&m); got != "nothing yet" && got != "price unknown (this model has none: set modelPricing)" {
		t.Errorf("the sum of the conversation before: %q", got)
	}
}

// The panel reads the events of an agent that has ended once: its last reply
// was missing.
func TestAgentCostWhenItEnds(t *testing.T) {
	usd := 1.5
	e := subagentEntry{TaskID: "t1"}
	e.absorbEvents("t1", []*core.Event{{Seq: 1, Type: "turn.start", Data: map[string]any{"budget": map[string]any{"used_cost": 1.0}}}})
	e.ended(&core.Task{ID: "t1", Spent: &core.TaskSpending{SpendingGroup: core.SpendingGroup{CostUSD: &usd}}})
	e.ended(&core.Task{ID: "t1", Spent: &core.TaskSpending{}})
	if e.cost() != 1.5 {
		t.Errorf("$%v, want 1.5", e.cost())
	}
}

// The searches that the provider charges were 0 in modelUsage.
func TestModelUsageSearches(t *testing.T) {
	raw, err := json.Marshal(core.Spending{InputTokens: 5, WebSearches: 2}.Group("big-1"))
	if err != nil {
		t.Fatal(err)
	}
	var row any
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	line := resultLine("success", "", "ses_1", map[string]any{"model_usage": []any{row, row}})
	u := line["modelUsage"].(map[string]map[string]any)["big-1"]
	if u["webSearchRequests"] != int64(4) {
		t.Errorf("%v", u)
	}
}
