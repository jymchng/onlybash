package termtext

import "testing"

func TestVisible(t *testing.T) {
	for in, want := range map[string]struct {
		text string
		n    int
	}{
		"plain\n\ttext":                            {"plain\n\ttext", 0},
		"hid\u200bden\U000e0041 text":              {"hidden text", 2},
		"a\u202eb\u2066c\u2069\u061c\u200e\u200fd": {"abcd", 6},
		"\ufeffa\u00adb\u2060c\u3164d":             {"abcd", 4},
		"a\x1b[2K\x07b\u009b":                      {"a[2Kb", 3},
		"r\u200dm \u200cx":                         {"rm x", 2},    // a joiner that joins nothing
		"ok\ufe0f\U000e0101":                       {"ok", 2},      // bytes hidden as selectors
		"❤\ufe0f\ufe0f\ufe01":                      {"❤\ufe0f", 2}, // one selector for a character
		"می\u200c\u200c\u200cخواهم":                {"می\u200cخواهم", 2},
		"می\u200b\u200cخواهم":                      {"می\u200cخواهم", 1},
		"🏴\U000e0068\U000e0069\U000e007f":          {"🏴", 3},            // no flag: a message
		"\u0600\u0661\u200b":                       {"\u0600\u0661", 1}, // an Arabic number sign is drawn
		"bad\xff\u200b":                            {"bad\xff", 1},
	} {
		if got, n := Visible(in); got != want.text || n != want.n {
			t.Errorf("%q: %q, %d removed; want %q, %d", in, got, n, want.text, want.n)
		}
	}
	for _, s := range []string{
		"", "проект", "プロジェクト\u3000一", "हिन्दी", "می\u200cخواهم", "क्\u200dष", "ന്\u200d ", "ශ්\u200dරී",
		"👩\u200d💻", "👩🏽\u200d🚀", "❤\ufe0f\u200d🔥", "🏳\ufe0f\u200d🌈", "1\ufe0f\u20e3", "ℹ\ufe0f", "㊗\ufe0f", "🇳🇴", flags[0], flags[2],
		"葛\U000e0100", "e\u0301",
	} {
		if got, n := Visible(s); got != s || n != 0 {
			t.Errorf("%q became %q (%d removed)", s, got, n)
		}
		if got := Printable(s); got != s {
			t.Errorf("Printable: %q became %q", s, got)
		}
	}
	// Printable writes out all that Visible removes.
	if got := Printable("ok\ufe0f\u3164\U000e0101"); got != `ok\ufe0f\u3164\U000e0101` {
		t.Errorf("Printable: %q", got)
	}
}
