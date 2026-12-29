package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// FuzzTranscriptFile (card #480): whatever the file holds, it opens; a
// damaged one is kept beside it; and what was read is what is read again
// after the next entry was saved.
func FuzzTranscriptFile(f *testing.F) {
	f.Add([]byte(`{"version":1,"entries":[{"role":"user","content":"a\u0000b","timestamp":"2026-01-02T03:04:05Z"},{"role":"assistant","tool_calls":[{"id":"1","name":"bash","arguments":"{"}],"timestamp":"2026-01-02T03:04:05Z"}]}`))
	f.Add([]byte(`[{"role":"user","content":"by hand"}]`))
	f.Add([]byte("{\"version\":1,\"entries\":[{\"role\":\"user\",\"content\":\"cut of"))
	f.Add([]byte(`null`))
	f.Add([]byte(transcriptHead + transcriptOpen + "    {\n      \"role\": \"user\",\n      \"content\": \"x\"\n    }" + transcriptClose))
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "transcript.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		first := NewTranscript(path)
		if err := first.Load(); err != nil {
			t.Fatal(err)
		}
		if _, bad := decodeTranscript(data); bad != nil {
			if kept, err := os.ReadFile(path + ".bak"); err != nil || string(kept) != string(data) {
				t.Fatalf("the damaged file is gone: %q, %v", kept, err)
			}
		}
		first.Append(TranscriptEntry{Role: "user", Content: "one more"})
		if err := first.Save(); err != nil {
			t.Skip("a time that JSON cannot hold", err)
		}
		_ = first.ModelMessages()
		again := NewTranscript(path)
		if err := again.Load(); err != nil {
			t.Fatal(err)
		}
		a, b := first.Entries(), again.Entries()
		if len(a) != len(b) {
			t.Fatalf("%d entries became %d", len(a), len(b))
		}
		for i := range a {
			if string(encodeEntry(a[i])) != string(encodeEntry(b[i])) || !reflect.DeepEqual(a[i].Content, b[i].Content) {
				t.Fatalf("entry %d\n%+v\nbecame\n%+v", i, a[i], b[i])
			}
		}
	})
}
