package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// A picture pasted into a conversation on another computer was kept here,
// where the host never finds it, and a dropped file was looked for there:
// neither said so.
func TestPicturesAndFilesForAHost(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	o := plainOpts()
	o.Client = client.New("http://127.0.0.1:1").Rebase("/v1/remote/hosts/gpu")
	m := pressPaste(t, newModel(o), withPicture(testPNG(t, 9)), "")
	if said := m.toast + fmt.Sprint(m.errTexts); m.input.Value() != "" || !strings.Contains(strings.Join(strings.Fields(said), " "), "cannot be pasted for gpu. Copy the file there") {
		t.Errorf("pasted: %q %s", m.input.Value(), said)
	}
	file := filepath.Join(t.TempDir(), "plan.pdf")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.notePaste(file)
	m.submitTyped("read " + file)
	m.submitTyped("read /srv/data/other.pdf")
	if said := fmt.Sprint(m.errTexts); strings.Count(said, "was not sent") != 1 || !strings.Contains(said, "looks for this path on gpu") {
		t.Errorf("%s", said)
	}
}
