package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Option is one value a plugin asks for (userConfig in plugin.json).
type Option struct {
	Key         string   `json:"-"`
	Type        string   `json:"type"` // string, number, boolean, directory or file
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Required    bool     `json:"required"`
	Default     any      `json:"default"`
	Choices     []string `json:"options"`
	Multiple    bool     `json:"multiple"`
	// Sensitive values are kept apart from the settings and never shown.
	Sensitive bool     `json:"sensitive"`
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`

	// Value is what counts: the saved one, else the default, else nil.
	Value any `json:"-"`
	// Saved says that the value is the person's or the administrator's.
	Saved bool `json:"-"`
}

// Values reads the saved option values of a plugin.
type Values func(id string) (map[string]any, error)

var optionKeyRE = lazyregexp.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

// readOptions reads userConfig in the order it is written.
func readOptions(raw json.RawMessage, problem func(string, ...any)) (out []Option) {
	if !set(raw) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		problem("userConfig: want an object")
		return nil
	}
	for dec.More() {
		t, err := dec.Token()
		var one json.RawMessage
		if err != nil || dec.Decode(&one) != nil {
			break // cannot happen: the manifest was read
		}
		o := Option{Key: t.(string)}
		strict := json.NewDecoder(bytes.NewReader(one))
		strict.DisallowUnknownFields()
		if err := strict.Decode(&o); err != nil {
			problem("option %q: %v", o.Key, err)
			continue
		}
		if why := o.wrong(); why != "" {
			problem("option %q: %s", o.Key, why)
			continue
		}
		if o.Title == "" {
			o.Title = o.Key
		}
		o.Title, o.Description = Clean(o.Title), Clean(o.Description)
		if slices.ContainsFunc(out, func(x Option) bool { return strings.EqualFold(x.Key, o.Key) }) {
			problem("option %q: it is there twice", o.Key) // one variable for hooks
			continue
		}
		out = append(out, o)
	}
	return out
}

// wrong says why the declaration cannot be used, and settles the default.
func (o *Option) wrong() string {
	if !optionKeyRE.MatchString(o.Key) {
		return "want letters, digits and _, not starting with a digit"
	}
	if !slices.Contains([]string{"string", "number", "boolean", "directory", "file"}, o.Type) {
		return "type is string, number, boolean, directory or file"
	}
	if len(o.Choices) > 0 && (o.Type != "string" || o.Multiple || o.Sensitive) {
		return "options are for a string that is neither multiple nor sensitive"
	}
	for _, c := range o.Choices {
		if n := len([]rune(c)); n == 0 || n > 64 || Clean(c) != c {
			return "each of options is a text of 1 to 64 characters"
		}
	}
	if o.Default == nil {
		return ""
	}
	v, err := o.Check(o.Default)
	if err != nil {
		return "default: " + err.Error()
	}
	o.Default = v
	return ""
}

// Check returns v in the form of the option's type: a string, float64, bool
// or []string. The error does not repeat the value.
func (o *Option) Check(v any) (any, error) {
	if o.Multiple && slices.Contains([]string{"string", "directory", "file"}, o.Type) {
		switch l := v.(type) {
		case string:
			return []string{l}, nil
		case []string:
			return l, nil
		case []any:
			out := make([]string, 0, len(l))
			for _, x := range l {
				s, ok := x.(string)
				if !ok {
					return nil, errors.New("want a list of texts")
				}
				out = append(out, s)
			}
			return out, nil
		}
		return nil, errors.New("want a list of texts")
	}
	switch x := v.(type) {
	case bool:
		if o.Type == "boolean" {
			return x, nil
		}
	case float64:
		if o.Type == "number" {
			if o.Min != nil && x < *o.Min {
				return nil, errs.Errorf("want at least %v", *o.Min)
			}
			if o.Max != nil && x > *o.Max {
				return nil, errs.Errorf("want at most %v", *o.Max)
			}
			return x, nil
		}
	case string:
		if o.Type == "number" || o.Type == "boolean" {
			break
		}
		if strings.ContainsAny(x, "\x00\n\r") {
			return nil, errors.New("want one line")
		}
		if x == "" && o.Required {
			return nil, errors.New("it is required")
		}
		if len(o.Choices) > 0 && !slices.Contains(o.Choices, x) {
			return nil, errs.Errorf("want one of: %s", strings.Join(o.Choices, ", "))
		}
		return x, nil
	}
	return nil, errs.Errorf("want a %s", o.Type)
}

// Parse reads what a person typed. A list is separated by commas.
func (o *Option) Parse(s string) (any, error) {
	s = strings.TrimSpace(s)
	switch o.Type {
	case "number":
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, errors.New("want a number")
		}
		return o.Check(n)
	case "boolean":
		switch strings.ToLower(s) {
		case "true", "yes", "y", "on":
			return true, nil
		case "false", "no", "n", "off":
			return false, nil
		}
		return nil, errors.New("want yes or no")
	}
	if o.Multiple {
		list := []string{}
		for _, x := range strings.Split(s, ",") {
			if x = strings.TrimSpace(x); x != "" {
				x, err := o.place(x)
				if err != nil {
					return nil, err
				}
				list = append(list, x)
			}
		}
		if len(list) == 0 && o.Required {
			return nil, errors.New("it is required")
		}
		return list, nil
	}
	s, err := o.place(s)
	if err != nil {
		return nil, err
	}
	return o.Check(s)
}

// place checks the path of a directory or file; other texts stay as they are.
func (o *Option) place(s string) (string, error) {
	if o.Type != "directory" && o.Type != "file" || s == "" {
		return s, nil
	}
	if rest, ok := strings.CutPrefix(s, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, rest)
		}
	}
	fi, err := os.Stat(s)
	if err != nil || !filepath.IsAbs(s) || fi.IsDir() != (o.Type == "directory") {
		return "", errs.Errorf("want the full path of a %s that exists", o.Type)
	}
	return s, nil
}

// Text is the value as a plugin gets it, "" for none.
func (o *Option) Text() string { return valueText(o.Value) }

func valueText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		return strings.Join(x, ",")
	}
	return ""
}

// Shown is the value for a person: a sensitive one is not repeated.
func (o *Option) Shown() string {
	switch {
	case o.Value == nil:
		return "not set"
	case o.Sensitive && o.Saved:
		return "set, not shown"
	case o.Sensitive:
		return "the plugin's default"
	}
	return Clean(o.Text())
}

// Hint says what to enter, for the prompt.
func (o *Option) Hint() string {
	what := o.Type
	switch {
	case len(o.Choices) > 0:
		what = strings.Join(o.Choices, " | ")
	case o.Multiple:
		what = map[string]string{"directory": "folders", "file": "files"}[o.Type]
		if what == "" {
			what = "texts"
		}
		what += ", separated by commas"
	case o.Type == "string":
		what = "text"
	case o.Type == "boolean":
		what = "yes or no"
	}
	if o.Sensitive {
		what += ", not shown as you type"
	}
	switch v := o.Value; {
	case v == nil && o.Default != nil:
		what += ", empty for " + Clean(valueText(o.Default))
	case v != nil && o.Sensitive:
		what += ", empty to keep it"
	case v != nil:
		what += ", empty for " + o.Shown()
	case o.Required:
		what += ", required"
	default:
		what += ", empty for none"
	}
	return what
}

// Missing reports a required option without a value.
func (o *Option) Missing() bool { return o.Required && o.Text() == "" }

// use gives the options their saved values.
func (l *loader) use(values map[string]any) {
	for i := range l.p.Options {
		o := &l.p.Options[i]
		o.Value = o.Default
		if v, ok := values[o.Key]; ok {
			if v, err := o.Check(v); err != nil {
				l.problem("option %q: the saved value does not count: %v", o.Key, err)
			} else {
				o.Value, o.Saved = v, true
			}
		}
		if strings.Contains(o.Key, ".") { // of a bundle, which reads it itself
			if s := o.Text(); o.Sensitive && s != "" {
				l.p.secrets = append(l.p.secrets, s)
			}
			continue
		}
		if o.Value == nil {
			if !o.Required { // left empty, which it may be
				l.options[o.Key] = ""
			}
			continue
		}
		l.options[o.Key] = o.Text()
		if o.Sensitive {
			if s := o.Text(); s != "" {
				l.p.secrets = append(l.p.secrets, s)
			}
			l.hidden[o.Key] = true
		}
	}
}

// secretsFile holds the sensitive option values, readable by the user only:
// plugin id → option → value.
func (s Store) secretsFile() string { return filepath.Join(s.Root, "options.json") }

// Secrets are the saved sensitive values of a plugin.
func (s Store) Secrets(id string) (map[string]any, error) {
	all, err := s.secrets()
	return all[id], err
}

// Secrets are the sensitive option values that stand in what the plugin runs.
func (p *Plugin) Secrets() []string { return p.secrets }

func (s Store) secrets() (map[string]map[string]any, error) {
	all := map[string]map[string]any{}
	data, err := disk.ReadFile(s.secretsFile())
	if errors.Is(err, fs.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &all) != nil { // the error could quote the file
		return nil, errs.Errorf("%s cannot be read as JSON", s.secretsFile())
	}
	return all, nil
}

// SetSecrets saves sensitive option values of a plugin; nil removes one. With
// a nil map all of them go.
func (s Store) SetSecrets(ctx context.Context, id string, values map[string]any) error {
	return s.locked(ctx, func() error {
		all, err := s.secrets()
		if err != nil {
			return err
		}
		if values == nil && all[id] == nil {
			return nil
		}
		if all[id] == nil {
			all[id] = map[string]any{}
		}
		for k, v := range values {
			if v == nil {
				delete(all[id], k)
			} else {
				all[id][k] = v
			}
		}
		if values == nil || len(all[id]) == 0 {
			delete(all, id)
		}
		data, err := json.MarshalIndent(all, "", " ")
		if err != nil {
			return err
		}
		return disk.Replace(s.secretsFile(), append(data, '\n'), 0o600)
	})
}
