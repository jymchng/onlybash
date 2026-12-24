package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A prompt typed while the history is rewritten is not lost, and nothing
// unreadable is thrown away.
func TestOldPrompts(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	if n, err := OldPrompts(time.Now(), true); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	now := time.Now()
	line := func(at time.Time, s string) string {
		return fmt.Sprintf(`{"display":%q,"timestamp":%d}`+"\n", s, at.UnixMilli())
	}
	keep := "odd\n" + `{"display":"x"}` + "\n" + line(now.Add(time.Hour), "ahead") + line(now, "new")
	if err := os.WriteFile(HistoryPath(), []byte(line(now.AddDate(0, 0, -9), "old")+keep), 0o600); err != nil {
		t.Fatal(err)
	}
	before := now.AddDate(0, 0, -7)
	if n, err := OldPrompts(before, false); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := OldPrompts(before, true); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if err := RewriteHistory(HistoryPath(), func(lines [][]byte) [][]byte {
		appendInput(t, line(now, "meanwhile"))
		return lines
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(HistoryPath()); string(b) != keep+line(now, "meanwhile") {
		t.Fatalf("%s", b)
	}
	if left, _ := filepath.Glob(filepath.Join(Home(), "*history*")); len(left) != 1 {
		t.Fatal(left)
	}
}

func appendInput(t *testing.T, s string) {
	t.Helper()
	f, err := os.OpenFile(HistoryPath(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestCheckCleanupDays(t *testing.T) {
	for days, bad := range map[int]bool{-1: true, 0: true, 1: false, 99999: false} {
		errs := (&Settings{CleanupPeriodDays: &days}).Check()
		if (len(errs) > 0) != bad || bad && !strings.Contains(errs[0].Error(), "cleanupPeriodDays") {
			t.Errorf("%d: %v", days, errs)
		}
	}
}
