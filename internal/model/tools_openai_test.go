package model

import "testing"

// Card #483: a tool that the OpenAI API would refuse is left out, but not for
// a server on this computer, which may take it.
func TestToolsForOpenAI(t *testing.T) {
	own := map[string]any{"type": "array"}
	tools := []ToolSchema{{Name: "good", Parameters: own},
		{Name: "changed", Description: "d", Parameters: own, OpenAI: &StrictTool{Description: "n d", Parameters: map[string]any{"type": "object"}}},
		{Name: "refused", Parameters: own, OpenAI: &StrictTool{Refused: true}, Strict: &StrictTool{Refused: true}}}
	for url, want := range map[string]int{"https://api.openai.com/v1": 2, "https://gateway.example/v1": 2, "http://127.0.0.1:1234/v1": 3} {
		got := forOpenAI(tools, url)
		if len(got) != want || got[1].Description != "n d" || got[1].Parameters["type"] != "object" || got[0].Parameters["type"] != "array" {
			t.Errorf("%s: %+v", url, got)
		}
	}
	if tools[1].Description != "d" {
		t.Error("the tools of the run changed")
	}
}
