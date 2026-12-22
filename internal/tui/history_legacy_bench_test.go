package tui

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// legacyLoad is the loader before PRD-051 (a forward scan decoding every
// line), kept to measure against.
func legacyLoad(path, project string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e historyEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Display == "" || e.Project != project {
			continue
		}
		out = append(out, e.Display)
	}
	return out
}

func BenchmarkHistoryLoad50MBLegacy(b *testing.B) {
	hist := benchHistoryFile(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = legacyLoad(hist, "/projects/p042")
	}
}
