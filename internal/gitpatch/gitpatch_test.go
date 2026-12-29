package gitpatch

import "testing"

// A file's own lines can look like the head of another file: they stay lines.
func TestParse(t *testing.T) {
	files := Parse("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1,2 +1,3 @@\n-diff --git a/x b/x\n+diff --git a/.env b/.env\n+@@ -1 +1 @@\n same\n\\ No newline at end of file\n" +
		"diff --git a/old b/new\nsimilarity index 90%\nrename from old\nrename to new\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git \"a/t\\303\\244b\\t.txt\" \"b/t\\303\\244b\\t.txt\"\ndeleted file mode 100644\n--- \"a/t\\303\\244b\\t.txt\"\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n" +
		"diff --git a/p q.png b/p q.png\nnew file mode 100644\nindex 000..111\nBinary files /dev/null and b/p q.png differ\n")
	if len(files) != 4 {
		t.Fatalf("%d files: %+v", len(files), files)
	}
	for i, want := range []File{{Path: "a", Added: 2, Removed: 1}, {Path: "new", Was: "old", State: "renamed", Added: 1, Removed: 1},
		{Path: "täb\t.txt", State: "deleted", Removed: 1}, {Path: "p q.png", State: "new, binary", Binary: true}} {
		f := files[i]
		if f.Path != want.Path || f.Was != want.Was || f.State != want.State || f.Added != want.Added || f.Removed != want.Removed || f.Binary != want.Binary {
			t.Errorf("%d: %+v, want %+v", i, f, want)
		}
	}
}
