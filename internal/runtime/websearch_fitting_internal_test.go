package runtime

import "testing"

func TestFitting(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query, title, snippet, url string
		want                       bool
	}{
		// Scripts without spaces, and words with endings.
		{"如何学习围棋", "围棋入门教程", "从零开始", "https://example.com/1", true},
		{"東京の天気予報", "天気 - 東京", "週間", "https://example.jp/", true},
		{"วิธีทำผัดไทย", "ผัดไทย สูตรง่าย", "", "https://example.co.th/", true},
		{"서울에서 부산까지 기차 시간", "서울 부산 KTX", "", "https://example.kr/", true},
		{"kubernetes pods terminated reasons", "Why was a pod terminating?", "", "https://example.com/", true},
		{"погода в Москве завтра утром", "Погода Москва", "", "https://example.ru/", true},
		{"Versicherung kündigen Frist Vorlage", "Krankenversicherung: Fristen", "", "https://example.de/", true},
		{"restaurants pres de Zürich centre", "Zurich restaurant guide", "", "https://example.ch/", true},
		// The good page is in another language.
		{"wie blinkt der Cursor in bubbletea", "bubbletea package", "TUI framework", "https://pkg.go.dev/x", true},
		{"comment configurer nftables sous debian", "Quick reference", "", "https://wiki.nftables.org/", true},
		{"kubernetes pod stuck terminating finalizers", "Kubernetes", "Production-grade orchestration", "https://kubernetes.io/", false},
		// Addresses, names, error texts.
		{"https://go.dev/doc/effective_go", "Effective Go", "", "https://go.dev/doc/effective_go", true},
		{"https://go.dev/doc/effective_go", "Cheap flights", "Book now", "https://flights.example.com/", false},
		{"example.org", "Example Domain", "", "https://www.example.org/", true},
		{"Ada Lovelace", "Lovelace, Countess of", "", "https://example.com/", true},
		{"connect ECONNREFUSED 127.0.0.1:5432", "What ECONNREFUSED means", "", "https://example.com/", true},
		{"panic: runtime error: index out of range [3] with length 3", "Index out of range in Go", "", "https://example.com/", true},
		{"panic: runtime error: index out of range [3] with length 3", "3 best 127 things", "", "https://example.com/", false},
		{"rust error E0502 cannot borrow", "E0502", "", "https://example.com/", true},
		{"rust error E0502 cannot borrow", "E0499", "", "https://example.com/", false},
		// Found in the snippet or the address only.
		{"weather paris tomorrow", "Forecast", "", "https://www.accuweather.com/en/fr/paris/", true},
		{"git rebase onto example", "Git - Install", "Get git", "https://git-scm.com/install/", false},
		{"42", "The answer is 42", "", "https://example.com/", true},
	} {
		got := len(fitting(c.query, []SearchResult{{Title: c.title, Snippet: c.snippet, URL: c.url}})) == 1
		if got != c.want {
			t.Errorf("%q with %q %s: kept %v", c.query, c.title, c.url, got)
		}
	}
}
