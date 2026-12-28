package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// --resume NAME (card #466): one of another worktree counts, one of another
// project does not, and of two with the name nobody chooses for the person.
func TestResumeNamesInTheWorktrees(t *testing.T) {
	root := t.TempDir()
	here, tree := filepath.Join(root, "shop"), filepath.Join(root, "tree")
	for _, args := range [][]string{{"init", "-q", "-b", "main", here}, {"-C", here, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", here, "worktree", "add", "-q", "-b", "other", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	task := func(id, dir string) *core.Task {
		return &core.Task{SessionID: id, CreatedAt: time.Now(), Metadata: map[string]string{"project_dir": dir}}
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []*core.Task{task("here", here), task("both", here), task("tree", tree), task("twin", tree), task("far", root)}})
	}))
	defer ts.Close()
	titles := map[string]string{"here": "Menu", "both": "Twice", "tree": "Phones", "twin": "Twice", "far": "Phones"}
	own := []*core.Task{task("here", here), task("both", here)}
	for _, tc := range []struct {
		name     string
		archived string
		want     []string
		trees    bool
	}{{"menu", "", []string{"here"}, false}, {"phones", "", []string{"tree"}, true}, {"twice", "", []string{"both", "twin"}, true},
		{"twice", "twin", []string{"both"}, false}, {"no", "", nil, false}} {
		got, trees, err := namedConversations(context.Background(), client.New(ts.URL), here, tc.name, own, titles, map[string]bool{tc.archived: true}, false)
		var ids []string
		for _, g := range got {
			ids = append(ids, g.SessionID)
		}
		if err != nil || trees != tc.trees || len(ids) != len(tc.want) || len(ids) > 0 && (ids[0] != tc.want[0] || ids[len(ids)-1] != tc.want[len(ids)-1]) {
			t.Errorf("%s: %q, trees %v, %v", tc.name, ids, trees, err)
		}
	}
}
