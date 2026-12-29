package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A turn asks about trust some sixty times. The store is read each time, but
// what the same content means is worked out once (card #499).
func TestFolderTrustIsDecodedOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for i := range 40 {
		if err := trustHash(fmt.Sprintf("/work/%d", i), "one"); err != nil {
			t.Fatal(err)
		}
	}
	read := func() folderTrusts {
		s, _, err := readFolderTrusts()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := read()
	if n := testing.AllocsPerRun(20, func() { read() }); n > 20 {
		t.Errorf("reading it again makes %.0f allocations", n)
	}

	// A change counts at once, and not for who asked before it.
	if err := trustHash("/work/3", "two"); err != nil {
		t.Fatal(err)
	}
	if err := trustHash("/work/3", "one"); err != nil { // moves it to the end
		t.Fatal(err)
	}
	s := read()
	if got := s.find("/work/3").Hashes; !slices.Equal(got, []string{"two", "one"}) {
		t.Errorf("after the change: %q", got)
	}
	if got := before.find("/work/3").Hashes; !slices.Equal(got, []string{"one"}) {
		t.Errorf("an answer from before became %q", got)
	}

	// By hand, too, and what cannot be read trusts nothing.
	path := filepath.Join(home, FolderTrustFile)
	for content, want := range map[string]int{`{"version":1,"folders":[{"folder":"/a"}]}`: 1, `{"version":1}`: 0} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := len(read().Folders); got != want {
			t.Errorf("%s: %d folders", content, got)
		}
	}
	for _, bad := range []string{`{"version":1,"folders":[`, `{"version":9}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if s, _, err := readFolderTrusts(); err == nil || len(s.Folders) > 0 {
			t.Errorf("%s: %v, %v", bad, s, err)
		}
	}
}

func BenchmarkFolderTrust(b *testing.B) {
	b.Setenv("ONLYBASH_HOME", b.TempDir())
	if err := changeFolderTrust("/work", func(f *folderTrust) { f.add("one") }); err != nil {
		b.Fatal(err)
	}
	s, path, _ := readFolderTrusts()
	s = s.clone()
	for i := range 99 {
		s.Folders = append(s.Folders, folderTrust{Folder: fmt.Sprintf("/home/person/work/project-%d", i), Hashes: s.Folders[0].Hashes, Repository: true})
	}
	if err := updateStore(path, func() (any, error) { return s, nil }); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, _, err := readFolderTrusts(); err != nil {
			b.Fatal(err)
		}
	}
}
