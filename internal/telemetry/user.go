package telemetry

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// UserID is the random id in dir that tells the usage of one person from that
// of another. It says nothing about them; who deletes the file gets a new one.
// It is made only once telemetry is on.
func UserID(dir string) string {
	path := filepath.Join(dir, "telemetry-id")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); len(id) == 64 {
			if _, err := hex.DecodeString(id); err == nil {
				return id
			}
		}
	}
	var b [32]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	if os.MkdirAll(dir, 0o700) == nil {
		_ = os.WriteFile(path, []byte(id+"\n"), 0o600)
	}
	return id
}
