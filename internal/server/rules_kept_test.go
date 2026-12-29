//go:build unix

package server

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// The rules are in the conversation's folder; an id cannot lead out of it.
func TestStrictRulesAreKept(t *testing.T) {
	dir := t.TempDir()
	srv := crashServer(t, dir, answers(1), nil)
	if got, err := srv.loadRules("ses_1"); err != nil || len(got.Deny)+len(got.Ask) != 0 {
		t.Fatalf("%v, %v", got, err)
	}
	want := runtime.StrictRules{Deny: []string{"Bash(rm *)"}, Ask: []string{"WebFetch"}}
	if err := srv.keepRules("ses_1", want); err != nil {
		t.Fatal(err)
	}
	if got, err := srv.loadRules("ses_1"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, %v", got, err)
	}
	if err := srv.keepRules("../ses_2", want); err == nil {
		t.Error("an id with a path was taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "ses_2")); err == nil {
		t.Error("written outside the folder")
	}
}
