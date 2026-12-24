package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

// A disk that was full when the key was first written left an empty file. No
// daemon could be reached with that, ever again.
func TestControlKeyThatWasCutShortIsReplaced(t *testing.T) {
	for _, was := range []string{"", "0123456789"} {
		m := Manager{Home: t.TempDir()}
		if err := os.MkdirAll(filepath.Dir(m.KeyPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.KeyPath(), []byte(was), 0o600); err != nil {
			t.Fatal(err)
		}
		key, err := m.ControlKey()
		if err != nil || len(key) != 32 {
			t.Fatalf("%q: key %q, %v", was, key, err)
		}
		if again, err := m.ControlKey(); err != nil || again != key {
			t.Fatalf("%q: then %q, %v", was, again, err)
		}
	}
}
