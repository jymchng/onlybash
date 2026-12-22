package model

import (
	"encoding/json"
	"strings"
	"testing"
)

// A reply without text is left out of the request: the API refuses blank
// text blocks.
func TestAnthropicLeavesOutBlankMessages(t *testing.T) {
	p, err := NewAnthropic(ProviderConfig{APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	for _, blank := range []string{"", " \n"} {
		out := p.buildRequest(Request{Messages: []Message{
			{Role: RoleUser, Content: "start it"},
			{Role: RoleAssistant, Content: blank, ToolCalls: []ToolCall{{ID: "c1", Name: "task", Arguments: "{}"}}},
			{Role: RoleTool, ToolCallID: "c1"},
			{Role: RoleAssistant, Content: blank},
			{Role: RoleUser, Content: "it finished"},
		}})
		var kinds []string
		for _, m := range out.Messages {
			for _, part := range m.Content {
				kinds = append(kinds, m.Role+":"+part.Type)
				if part.Type == "text" && strings.TrimSpace(part.Text) == "" {
					t.Errorf("blank text block in %+v", m)
				}
			}
		}
		if got := strings.Join(kinds, " "); got != "user:text assistant:tool_use user:tool_result user:text" {
			raw, _ := json.Marshal(out.Messages)
			t.Errorf("%q: %s\n%s", blank, got, raw)
		}
	}
}
