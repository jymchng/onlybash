package plugins

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeZip(t *testing.T, name string, files ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for i := 0; i < len(files); i += 2 {
		h := &zip.FileHeader{Name: files[i], Method: zip.Deflate}
		h.SetMode(0o644)
		if strings.HasSuffix(files[i], ".sh") {
			h.SetMode(0o755)
		} else if strings.HasPrefix(files[i+1], "link:") {
			h.SetMode(os.ModeSymlink | 0o777)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

const helloManifest = `{"name":"hello"}`

func TestSessionDirsOfAnArchive(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "zips")
	flat := writeZip(t, "hello.zip", ".claude-plugin/plugin.json", helloManifest, "skills/hi/SKILL.md", "Say hi.", "run.sh", "true", "skills/evil", "link:/etc/passwd")
	dirs, err := SessionDirs(flat, cache)
	if err != nil || len(dirs) != 1 || filepath.Base(dirs[0]) != "hello" {
		t.Fatalf("%q, %v", dirs, err)
	}
	if b, err := os.ReadFile(filepath.Join(dirs[0], "skills", "hi", "SKILL.md")); err != nil || string(b) != "Say hi." {
		t.Errorf("%q, %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(dirs[0], "skills", "evil")); err == nil {
		t.Error("a link was unpacked")
	}
	if again, err := SessionDirs(flat, cache); err != nil || !slices.Equal(again, dirs) {
		t.Errorf("a second time: %q, %v", again, err)
	}
	// Many archives hold one folder with everything in it.
	inner := writeZip(t, "hello-1.2.zip", "hello-1.2/.claude-plugin/plugin.json", helloManifest)
	if dirs, err = SessionDirs(inner, cache); err != nil || len(dirs) != 1 || !fileThere(dirs[0], claudeManifest) {
		t.Errorf("%q, %v", dirs, err)
	}
	// One that nobody gave for long goes.
	old := time.Now().Add(-2 * archiveKept)
	if err := os.Chtimes(filepath.Dir(filepath.Dir(dirs[0])), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := SessionDirs(flat, cache); err != nil || fileThere(dirs[0], claudeManifest) {
		t.Errorf("an old archive stayed (%v)", err)
	}
}

func fileThere(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
	return err == nil
}

func TestSessionDirsRefuses(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "zips")
	text := filepath.Join(t.TempDir(), "notes.txt")
	broken := filepath.Join(t.TempDir(), "broken.zip")
	for _, f := range []string{text, broken} {
		if err := os.WriteFile(f, []byte("no archive"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{text, broken, filepath.Join(cache, "none"),
		writeZip(t, "out.zip", "../../out.txt", "x"), writeZip(t, "abs.zip", "/tmp/out.txt", "x"), writeZip(t, "back.zip", "..\\out.txt", "x")} {
		if dirs, err := SessionDirs(p, cache); err == nil {
			t.Errorf("%s gave %q", p, dirs)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(cache, "*")); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

func TestSessionDirsOfAFolderOfPlugins(t *testing.T) {
	top := t.TempDir()
	add := func(name, text string) {
		p := filepath.Join(top, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dirs := func() (out []string) {
		list, err := SessionDirs(top, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range list {
			rel, _ := filepath.Rel(top, d)
			out = append(out, rel)
		}
		return out
	}
	if got := dirs(); !slices.Equal(got, []string{"."}) {
		t.Errorf("an empty folder: %q", got)
	}
	add("a/.claude-plugin/plugin.json", helloManifest)
	add("b/.claude-plugin/plugin.json", `{"name":"b"}`)
	add(".hidden/.claude-plugin/plugin.json", helloManifest)
	add("docs/readme.md", "x")
	if got := dirs(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("a folder of plugins: %q", got)
	}
	add("skills/x/SKILL.md", "x") // now it is a plugin itself
	if got := dirs(); !slices.Equal(got, []string{"."}) {
		t.Errorf("a plugin: %q", got)
	}
}

// The archive's name becomes a folder's. One that is no name led to the cache
// itself, with whatever else was in it.
func TestSessionDirsRefusesNamesThatAreNoFolder(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "zips")
	good := writeZip(t, "hello.zip", ".claude-plugin/plugin.json", helloManifest)
	if _, err := SessionDirs(good, cache); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".zip", "..zip", "...zip", "....zip", " .zip", ".ZIP", "..Zip", "hello..zip", "hello .zip",
		"con.zip", "NUL.zip", "aux.old.zip", "con .x.zip", "com1.zip", "Lpt9.ZIP", "com¹.zip", "conin$.zip"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Logf("%q cannot be written here: %v", name, err)
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue // Windows wrote it under another name, or to a device
		}
		if dirs, err := SessionDirs(path, cache); err == nil || !strings.Contains(err.Error(), "rename the archive") {
			t.Errorf("%q: %q, %v", name, dirs, err)
		}
	}
	for _, name := range []string{"console.zip", "com10.zip", "com.zip", "hello-1.2.zip", ".hidden.zip", "a..b.zip"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if dirs, err := SessionDirs(path, cache); err != nil || len(dirs) != 1 || filepath.Base(dirs[0]) != strings.TrimSuffix(name, ".zip") {
			t.Errorf("%q: %q, %v", name, dirs, err)
		}
	}
}

// Said for every system, also where such a file cannot be made.
func TestFolderName(t *testing.T) {
	for _, name := range []string{"", ".", "..", "...", " ", "x.", "x ", "con", "Con.x", "nul ", "com1", "LPT³"} {
		if folderName(name) == nil {
			t.Errorf("%q is taken", name)
		}
	}
	for _, name := range []string{"hello", "hello-1.2", ".x", "com", "com0", "lpt10", "1", "my plugin"} {
		if err := folderName(name); err != nil {
			t.Error(err)
		}
	}
}
