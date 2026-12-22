package schedule

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func TestParseAdd(t *testing.T) {
	dir := t.TempDir()
	in, err := ParseAdd([]string{"--every", "2h", "check", "the deps", "--dir", "sub", "--max-turns=5"}, dir)
	want := core.ScheduleRequest{EverySeconds: 7200, Prompt: "check the deps", ProjectDir: filepath.Join(dir, "sub"), MaxTurns: 5}
	if err != nil || !reflect.DeepEqual(in, want) {
		t.Fatalf("%+v %v", in, err)
	}
	if in, err = ParseAdd([]string{"--session", "ses_1", "--daily", "09:00", "x"}, "/p"); err != nil || in.ProjectDir != "" {
		t.Fatalf("%+v %v", in, err)
	}
	for _, bad := range [][]string{{"--every", "soon", "x"}, {"--every", "0s", "x"}, {"--nope", "x"}} {
		if _, err := ParseAdd(bad, "/p"); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestSplit(t *testing.T) {
	got, err := Split(`add --weekly "mon,wed 09:00"  check\ it 'a "b"' ""`)
	if want := []string{"add", "--weekly", "mon,wed 09:00", "check it", `a "b"`, ""}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := Split(`add "x`); err == nil {
		t.Fatal("an open quote was accepted")
	}
}

func TestCardShowsExpiryAndMode(t *testing.T) {
	s, err := core.NewSchedule(core.ScheduleRequest{Prompt: "a\x1b[2Jb", Daily: "09:00", ProjectDir: t.TempDir(), PermissionMode: "bypassPermissions"},
		time.Date(2026, 3, 2, 8, 0, 0, 0, time.Local), time.Local)
	if err != nil {
		t.Fatal(err)
	}
	card := Card(s.View(3, time.Local))
	for _, want := range []string{"daily at 09:00", "bypassPermissions; every command runs without asking", "expires:  Wed 2026-04-01 08:00", "Mon 2026-03-02 09:00, Tue 2026-03-03 09:00, Wed 2026-03-04 09:00"} {
		if !strings.Contains(card, want) {
			t.Errorf("no %q in\n%s", want, card)
		}
	}
	if strings.Contains(card, "\x1b") {
		t.Error("control characters reach the terminal")
	}
}
