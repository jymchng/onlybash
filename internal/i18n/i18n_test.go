package i18n

import "testing"

func TestChoose(t *testing.T) {
	for _, c := range []struct {
		setting, all, messages, lang, want string
	}{
		{"", "", "", "de_DE.UTF-8", "en"}, // never by surprise
		{"de", "", "", "en_US.UTF-8", "de"},
		{"auto", "", "", "de_AT.UTF-8", "de"},
		{"auto", "", "", "de", "de"},
		{"auto", "C.UTF-8", "", "de_DE.UTF-8", "en"},
		{"auto", "", "de_DE", "en_US", "de"},
		{"auto", "", "", "den_CA", "en"},
		{"auto", "", "", "", "en"},
	} {
		env := map[string]string{"LC_ALL": c.all, "LC_MESSAGES": c.messages, "LANG": c.lang}
		if got := Choose(c.setting, func(k string) string { return env[k] }); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestUse(t *testing.T) {
	t.Cleanup(func() { Use("en") })
	if !Use("de") || Current() != "de" || T("esc to interrupt") != "esc unterbricht" || T("not there") != "not there" {
		t.Errorf("de: %s, %q", Current(), T("esc to interrupt"))
	}
	if a, b := N(1, "← %d agent", "← %d agents"), N(3, "← %d agent", "← %d agents"); a != "← 1 Agent" || b != "← 3 Agenten" {
		t.Errorf("%q %q", a, b)
	}
	if got := F("Context left until auto-compact: %d%%", 7); got != "Kontext bis zum automatischen Zusammenfassen: 7%" {
		t.Error(got)
	}
	if got := N(1, "%d thing of %s", "%d things of %s", "mine"); got != "1 thing of mine" {
		t.Error(got)
	}
	if Use("xx") || Current() != "en" || T("esc to interrupt") != "esc to interrupt" {
		t.Error("an unknown language is not English")
	}
}

// BenchmarkEnglish is what a text costs somebody who changed nothing.
func BenchmarkEnglish(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = T("esc to interrupt")
	}
}
