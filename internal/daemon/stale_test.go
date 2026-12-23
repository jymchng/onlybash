package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

// PRD-052 S52-1: a release daemon is stale on another version; dev builds
// are told apart by build id; a lock without one compares by version.
func TestStale(t *testing.T) {
	cases := []struct {
		lock           Lock
		version, build string
		want           bool
	}{
		{Lock{Version: "0.8.137"}, "0.8.138", "", true},
		{Lock{Version: "0.8.138", BuildID: "aaa"}, "0.8.138", "bbb", false},
		{Lock{Version: "dev", BuildID: "aaa"}, "dev", "bbb", true},
		{Lock{Version: "dev", BuildID: "aaa"}, "dev", "aaa", false},
		{Lock{Version: "dev"}, "dev", "bbb", false},
	}
	for i, c := range cases {
		hashed := false
		id := func() string { hashed = true; return c.build }
		if got := Stale(&c.lock, c.version, id); got != c.want {
			t.Errorf("case %d: got %v", i, got)
		}
		// The id is a hash of the whole binary, on every command: only a
		// comparison of two development builds is worth it.
		if need := c.version == "dev" && c.lock.BuildID != ""; hashed != need {
			t.Errorf("case %d: build id computed: %v, needed: %v", i, hashed, need)
		}
	}
	if Stale(nil, "x", func() string { t.Error("build id computed without a lock"); return "y" }) {
		t.Error("nil lock stale")
	}
}

func TestBuildID(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	_ = os.WriteFile(a, []byte("one"), 0o600)
	_ = os.WriteFile(b, []byte("two"), 0o600)
	if BuildID(a) == "" || BuildID(a) == BuildID(b) || len(BuildID(a)) != 16 {
		t.Fatalf("%q %q", BuildID(a), BuildID(b))
	}
	if BuildID(filepath.Join(dir, "none")) != "" {
		t.Fatal("missing file has an id")
	}
}
