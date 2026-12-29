package main

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// Who started in another folder is told how to find the conversation (card #510).
func TestNoConversationHereSaysWhereTheOthersAre(t *testing.T) {
	srv, _, _ := scaleServer(t, "", "")
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()
	dir := t.TempDir()
	_, _, _, err := selectConversation(context.Background(), client.New(hs.URL), dir, true, false, nil, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "no conversations in "+dir) || !strings.Contains(err.Error(), "ctrl+a") {
		t.Fatalf("--continue in an empty folder: %v", err)
	}
}
