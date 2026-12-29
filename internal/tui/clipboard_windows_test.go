package tui

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/atotto/clipboard"
)

func TestCopyKeepsUmlauts(t *testing.T) {
	want := "Grüße, 日本 🙂\r\nsecond line"
	if via := copyToClipboard(want); via == "" {
		t.Error("it says that the terminal has to do it")
	}
	if got, err := clipboard.ReadAll(); got != want {
		t.Errorf("%q, %v", got, err)
	}
	// As /copy does in WSL.
	for _, want := range []string{want, "a", "ab", "über", "日本", "fn main() {}"} {
		cmd := exec.Command("clip.exe")
		cmd.Stdin = bytes.NewReader(utf16Text(want))
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if got, err := clipboard.ReadAll(); got != want {
			t.Errorf("clip.exe: %q, want %q, %v", got, want, err)
		}
	}
}
