//go:build windows || (unix && !aix)

package memory

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestNotesSaveHonorsDeadlineWhileLocked(t *testing.T) {
	t.Parallel()
	n := Notes{Dir: t.TempDir()}
	unlock, err := LockFile(t.Context(), filepath.Join(n.Dir, ".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := n.Save(ctx, Version(""), "blocked"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("save while locked: %v", err)
	}
}
