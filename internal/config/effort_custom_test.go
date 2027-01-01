package config

import (
	"strings"
	"testing"
)

// A level of one's own has no rank, so no limit lets it through: what is sent
// in its place is the limit (card #539).
func TestCustomEffortIsNotAboveTheLimit(t *testing.T) {
	for _, c := range []struct{ id, most, want string }{
		{"gpt-5.6", "low", "low"}, {"gpt-5.6", "medium", "medium"}, {"gpt-5.6", "high", "high"}, {"gpt-5.6", "xhigh", "xhigh"},
		{"claude-opus-4-8", "high", "high"}, {"claude-opus-4-8", "xhigh", "xhigh"},
		{"gpt-5.6", "", "turbo"},
	} {
		if got := CappedEffort(c.id, "turbo", c.most); got != c.want {
			t.Errorf("%s with the limit %q: %q, want %q", c.id, c.most, got, c.want)
		}
	}
	// "MAX" is no level the limit knows, either.
	if got := CappedEffort("gpt-5.6", "MAX", "low"); got != "low" {
		t.Errorf("MAX with the limit low: %q", got)
	}
}

// The same with files: a word nobody knows as a limit is no limit and does not
// lift another file's.
func TestCustomEffortAndTheFilesLimits(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no limit":                 {map[string]string{"project": `{"effortLevel":"turbo"}`}, "turbo"},
		"managed":                  {map[string]string{"managed": `{"maxEffortLevel":"medium"}`, "project": `{"effortLevel":"turbo"}`}, "medium"},
		"a word as the project's":  {map[string]string{"managed": `{"maxEffortLevel":"medium"}`, "project": `{"effortLevel":"turbo","maxEffortLevel":"turbo"}`}, "medium"},
		"a word for the model":     {map[string]string{"managed": `{"maxEffortLevel":"medium"}`, "user": `{"modelSettings":{"gpt-5.6":{"effortLevel":"turbo","maxEffortLevel":"turbo"}}}`}, "medium"},
		"a word in the same file":  {map[string]string{"user": `{"effortLevel":"turbo","maxEffortLevel":"medium","modelSettings":{"gpt-5.6":{"maxEffortLevel":"turbo"}}}`}, "medium"},
		"max for the model: none":  {map[string]string{"managed": `{"maxEffortLevel":"medium","modelSettings":{"gpt-5.6":{"maxEffortLevel":"max"}}}`, "user": `{"effortLevel":"turbo"}`}, "turbo"},
		"the person's own setting": {map[string]string{"user": `{"maxEffortLevel":"low","effortLevel":"turbo"}`}, "low"},
	} {
		t.Run(name, func(t *testing.T) {
			effortFiles(t, c.files)
			e, err := LoadEffort(nil)
			if err != nil {
				t.Fatal(err)
			}
			level := e.For("gpt-5.6").Level
			if level != "turbo" {
				t.Fatalf("the files give %q", level)
			}
			if got := e.Taken("openai", "gpt-5.6", level); got != c.want {
				t.Errorf("runs at %q, want %q", got, c.want)
			}
			if got := CappedEffort("gpt-5.6", level, EffortCap("", nil)("gpt-5.6")); c.files["project"] == "" && got != c.want {
				t.Errorf("a run asks for %q, want %q", got, c.want)
			}
		})
	}
}

// Such a word as a limit of the administrator's stops the run instead.
func TestCustomEffortAsTheManagedLimit(t *testing.T) {
	effortFiles(t, map[string]string{"managed": `{"maxEffortLevel":"medium","modelSettings":{"gpt-5.6":{"maxEffortLevel":"turbo"}}}`, "user": `{"effortLevel":"turbo"}`})
	if _, err := LoadEffort(nil); err == nil || !strings.Contains(err.Error(), `modelSettings.gpt-5.6.maxEffortLevel: "turbo"`) {
		t.Errorf("the run goes on: %v", err)
	}
}

// What a settings file may say: a custom level, but neither max nor a slip.
func TestCustomEffortInSettings(t *testing.T) {
	for word, want := range map[string]string{"turbo": "", "minimal": "", "gpt-x_1.5": "", "max": "effortLevel", "hihg": "high", "High": "high", "very high": "effortLevel", "auto": "effortLevel"} {
		s, err := ParseSettingsArg(`{"effortLevel":"` + word + `"}`)
		if err != nil {
			t.Fatal(err)
		}
		said := ""
		for _, e := range s.Check() {
			said += e.Error()
		}
		if (said == "") != (want == "") || !strings.Contains(said, want) {
			t.Errorf("%q: said %q, want %q", word, said, want)
		}
	}
	e := effortFilesLoaded(t, `{"providers":{"few":{"api":"openai","baseUrl":"http://x/v1","reasoning":{"efforts":["turbo"]}},"none":{"api":"openai","baseUrl":"http://x/v1","reasoning":{"efforts":[]}}}}`)
	for _, c := range [][3]string{{"few", "turbo", "turbo"}, {"few", "other", ""}, {"few", "max", "high"}, {"none", "turbo", ""}, {"openai", "max", "max"}, {"openai", "xhigh", "xhigh"}, {"chatgpt", "max", "max"}} {
		if got := e.Taken(c[0], "m", c[1]); got != c[2] {
			t.Errorf("%s takes %q as %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if next, err := e.Save("m", "turbo"); err != nil || next.For("m").Level != "turbo" {
		t.Errorf("saved %v, %v", next, err)
	}
}

func effortFilesLoaded(t *testing.T, user string) *EffortSettings {
	t.Helper()
	effortFiles(t, map[string]string{"user": user})
	e, err := LoadEffort(nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// A limit that is set while a program runs counts there too; the level does
// not change with the file.
func TestLimitsReadAgain(t *testing.T) {
	effortFiles(t, map[string]string{"user": `{"effortLevel":"xhigh"}`})
	e, err := LoadEffort(nil)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{`{"effortLevel":"low","maxEffortLevel":"medium"}`: "medium", `{"effortLevel":"low"}`: "xhigh"} {
		effortFiles(t, map[string]string{"user": file})
		now := e.WithLimits()
		if got := now.For("gpt-5.6").Level; got != "xhigh" {
			t.Errorf("%s: the level is %q", file, got)
		}
		if got := now.Taken("openai", "gpt-5.6", "xhigh"); got != want {
			t.Errorf("%s: runs at %q, want %q", file, got, want)
		}
	}
	if (*EffortSettings)(nil).WithLimits() != nil {
		t.Error("settings out of nothing")
	}
}
