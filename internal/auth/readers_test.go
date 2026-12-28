package auth

import (
	"path/filepath"
	"testing"
	"time"
)

// Every turn reads the stored key: reading does not wait for another read,
// only for a change.
func TestReadersDoNotWaitForEachOther(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := s.Put("x", Credential{Type: "api_key", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	s.mu.RLock() // a read that takes long
	got := make(chan string, 1)
	go func() { got <- NewStore(filepath.Dir(s.path)).APIKey("x") }()
	select {
	case k := <-got:
		if k != "k" {
			t.Errorf("%q", k)
		}
	case <-time.After(10 * time.Second):
		t.Error("a read waits for another one")
	}
	s.mu.RUnlock()
}
