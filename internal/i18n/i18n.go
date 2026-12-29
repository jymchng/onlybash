// Package i18n has the interface in another language (docs/i18n.md).
//
// The English text stands in the code and is the key of its translation. What
// has none shows in English. Only what a person reads on the screen goes
// through here: what a model reads, logs, JSON, setting names and commands
// stay as they are, and so does everything the daemon says, which never
// calls Use.
package i18n

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/errs"
)

//go:embed *.json
var files embed.FS

// Language is one that the interface has.
type Language struct {
	Code string // as in interfaceLanguage and the name of its file
	Name string // in itself
	// form names the plural form for n; the file has a text for each of Forms.
	form  func(n int) string
	Forms []string
}

// Languages are English, which is in the code, and those with a file.
var Languages = []Language{
	{Code: "en", Name: "English", form: oneOrOther, Forms: []string{"one", "other"}},
	{Code: "de", Name: "Deutsch", form: oneOrOther, Forms: []string{"one", "other"}},
}

func oneOrOther(n int) string {
	if n == 1 {
		return "one"
	}
	return "other"
}

// Text is a translation: One text, or one for each plural form.
type Text struct {
	One   string
	Forms map[string]string
}

// UnmarshalJSON reads "text" or {"one": "text", "other": "texts"}.
func (t *Text) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '{' {
		return json.Unmarshal(b, &t.Forms)
	}
	return json.Unmarshal(b, &t.One)
}

// MarshalJSON writes what UnmarshalJSON reads, with < and > as they are.
func (t Text) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if t.Forms != nil {
		err := enc.Encode(t.Forms)
		return b.Bytes(), err
	}
	err := enc.Encode(t.One)
	return b.Bytes(), err
}

type catalogue struct {
	Language
	texts map[string]Text
}

// current is nil for English, which then costs one comparison a text.
var current atomic.Pointer[catalogue]

// Use turns the interface to the language with this code and reports whether
// there is one. With an unknown code it is English.
func Use(code string) bool {
	for _, l := range Languages {
		if l.Code != code {
			continue
		}
		if code == "en" {
			break
		}
		if c := current.Load(); c != nil && c.Code == code {
			return true
		}
		texts, err := Load(code)
		if err != nil {
			current.Store(nil)
			return false
		}
		current.Store(&catalogue{l, texts})
		return true
	}
	current.Store(nil)
	return code == "en"
}

// Load reads the texts of a language.
func Load(code string) (map[string]Text, error) {
	b, err := files.ReadFile(code + ".json")
	if err != nil {
		return nil, errs.Errorf("i18n: %w", err)
	}
	var texts map[string]Text
	if err := json.Unmarshal(b, &texts); err != nil {
		return nil, errs.Errorf("i18n: %s.json: %w", code, err)
	}
	return texts, nil
}

// Current is the code of the language in use.
func Current() string {
	if c := current.Load(); c != nil {
		return c.Code
	}
	return "en"
}

// Choose gives the code for a value of the setting: nothing is English, and
// "auto" is what the locale in the environment says, English if the
// interface does not have that language.
func Choose(setting string, getenv func(string) string) string {
	if setting != "auto" {
		if setting == "" {
			return "en"
		}
		return setting
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := getenv(name)
		if v == "" {
			continue
		}
		code, _, _ := strings.Cut(strings.ToLower(v), "_") // de_DE.UTF-8
		code, _, _ = strings.Cut(code, ".")
		for _, l := range Languages {
			if l.Code == code {
				return code
			}
		}
		break // the first that is set counts, as for other programs
	}
	return "en"
}

// T is text in the language of the interface. text is a literal, so that the
// list of texts can be made from the code (internal/i18n/texts).
func T(text string) string {
	c := current.Load()
	if c == nil {
		return text
	}
	return c.look(text)
}

// Mark marks a literal whose text is looked up later, with Look.
func Mark(text string) string { return text }

// Look is T for a text that was marked where it is written. What is not in
// the catalogue, such as a description of the user's own, stays as it is.
func Look(text string) string { return T(text) }

// F is fmt.Sprintf with the format in the language of the interface. A
// translation may use the arguments in another order: %[2]s.
func F(format string, args ...any) string {
	c := current.Load()
	if c == nil {
		return fmt.Sprintf(format, args...)
	}
	return fmt.Sprintf(c.look(format), args...)
}

// N is a text that counts: both formats take n as their first argument and
// args after it. many is the key.
func N(n int, one, many string, args ...any) string {
	format := many
	if n == 1 {
		format = one
	}
	if c := current.Load(); c != nil {
		if t := c.texts[many].Forms[c.form(n)]; t != "" {
			format = t
		}
	}
	return fmt.Sprintf(format, append([]any{n}, args...)...)
}

func (c *catalogue) look(text string) string {
	if t := c.texts[text].One; t != "" {
		return t
	}
	return text
}

// Has reports whether the interface's language has a text for a literal.
func Has(text string) bool {
	c := current.Load()
	if c == nil {
		return true
	}
	t, ok := c.texts[text]
	return ok && (t.One != "" || len(t.Forms) > 0)
}
