package mcp

import (
	"strings"
	"testing"
)

func TestMaxMCPOutputTokens(t *testing.T) {
	t.Setenv("MAX_MCP_OUTPUT_TOKENS", "10")
	r := CallResult{Content: []Content{{Type: "text", Text: strings.Repeat("x", 100)}}}
	got := CapOutput(r.Text())
	if !strings.HasPrefix(got, strings.Repeat("x", 40)+"\n[output truncated") {
		t.Fatalf("got %q", got)
	}
	r.Content[0].Text = "short"
	if CapOutput(r.Text()) != "short" {
		t.Fatal("short output changed")
	}
}
