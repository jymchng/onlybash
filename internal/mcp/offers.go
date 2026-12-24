package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// What a server offers beside its tools: resources, which a person mentions
// as @server:uri and the model reads, and prompts, which are commands.
// Everything here is written by the server, so it is shown only made safe.

const (
	maxOffered     = 1000 // resources, and prompts, kept of one server
	maxDescription = 300  // characters of a description
	offersTimeout  = 10 * time.Second
)

// ResourceRead and PromptGet end the names that permission rules and hooks see
// for these: "mcp__server__resources/read". A tool's name has no slash, so none
// can have the same one, and a rule for the whole server covers them.
const (
	ResourceRead = "__resources/read"
	PromptGet    = "__prompts/get"
)

// Resource is something a server can hand out.
type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// Prompt is a prompt a server offers as a command.
type Prompt struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptArgument is one word after a prompt's command.
type PromptArgument struct {
	Name     string `json:"name"`
	Required bool   `json:"required,omitempty"`
}

// Hint is the arguments as a command's usage: "<repo> [label]".
func (p *Prompt) Hint() string {
	words := make([]string, len(p.Arguments))
	for i, a := range p.Arguments {
		if words[i] = "[" + a.Name + "]"; a.Required {
			words[i] = "<" + a.Name + ">"
		}
	}
	return strings.Join(words, " ")
}

// fill gives the words after the command to the arguments, in their order;
// the last one takes what is left.
func (p *Prompt) fill(words string) (map[string]string, error) {
	out := map[string]string{}
	rest := strings.TrimSpace(words)
	for i, a := range p.Arguments {
		word := rest
		if n := strings.IndexFunc(rest, unicode.IsSpace); n >= 0 && i < len(p.Arguments)-1 {
			word, rest = rest[:n], strings.TrimSpace(rest[n:])
		} else {
			rest = ""
		}
		if word != "" {
			out[a.Name] = word
		} else if a.Required {
			return nil, errs.Errorf("it needs %s", p.Hint())
		}
	}
	if rest != "" {
		return nil, errors.New("it takes no arguments")
	}
	return out, nil
}

// Live is a connected server, for what is not a tool.
type Live struct {
	Name string
	// Resources and Prompts are what it had when it was connected.
	Resources []Resource
	Prompts   []Prompt
	// Reads reports that it hands out resources.
	Reads   bool
	client  *Client
	timeout time.Duration
	lost    func(context.Context, error)
}

// RuleName is the name of what, ResourceRead or PromptGet, on this server.
func (l *Live) RuleName(what string) string { return "mcp__" + sanitize(l.Name) + what }

// CommandNames are the names of the command for a prompt, without the slash:
// the one shown, and Claude Code's other one.
func CommandNames(server, prompt string) (shown, other string) {
	return server + ":" + prompt, "mcp__" + sanitize(server) + "__" + prompt
}

func (l *Live) call(ctx context.Context, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	err := l.client.call(ctx, method, params, out)
	l.lost(ctx, err)
	return err
}

// Changed reports that the server said one of its lists changed, which counts
// once Manager.Tools has read them again.
func (l *Live) Changed() bool { return l.client.changed.Load() }

// List asks the server for its resources as they are now.
func (l *Live) List(ctx context.Context) ([]Resource, error) {
	ctx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	list, err := l.client.listResources(ctx)
	l.lost(ctx, err)
	return list, err
}

// Read returns a resource as text.
func (l *Live) Read(ctx context.Context, uri string) (string, error) {
	var res struct {
		Contents []struct {
			URI, Text, Blob string
			MimeType        string
		}
	}
	if err := l.call(ctx, "resources/read", map[string]any{"uri": uri}, &res); err != nil {
		return "", err
	}
	parts := make([]string, len(res.Contents))
	for i, c := range res.Contents {
		if parts[i] = c.Text; c.Text == "" && c.Blob != "" {
			parts[i] = fmt.Sprintf("[%s: %s, %d base64 bytes, not shown]", c.URI, c.MimeType, len(c.Blob))
		}
	}
	return capOutput(strings.Join(parts, "\n")), nil
}

// Prompt returns the text of a prompt; words is what follows its command.
func (l *Live) Prompt(ctx context.Context, p *Prompt, words string) (string, error) {
	args, err := p.fill(words)
	if err != nil {
		return "", err
	}
	var res struct {
		Messages []struct {
			Role    string
			Content Content
		}
	}
	if err := l.call(ctx, "prompts/get", map[string]any{"name": p.Name, "arguments": args}, &res); err != nil {
		return "", err
	}
	all := CallResult{}
	for _, m := range res.Messages {
		if m.Role == "assistant" {
			m.Content.Text = "Assistant: " + m.Content.Text
		}
		all.Content = append(all.Content, m.Content)
	}
	text := all.Text()
	if strings.TrimSpace(text) == "" {
		return "", errors.New("the server's prompt is empty")
	}
	return text, nil
}

// listAll follows the pages of a list; most is how many items to keep.
func listAll[T any](ctx context.Context, c *Client, method, key string, most int) ([]T, error) {
	var all []T
	params := map[string]any{}
	for page := 0; page < 100 && len(all) < most; page++ {
		var res map[string]json.RawMessage
		if err := c.call(ctx, method, params, &res); err != nil {
			return nil, err
		}
		var items []T
		if raw := res[key]; len(raw) > 0 {
			if err := json.Unmarshal(raw, &items); err != nil {
				return nil, errs.Errorf("%s: decode result: %w", method, err)
			}
		}
		all = append(all, items...)
		var next string
		if json.Unmarshal(res["nextCursor"], &next) != nil || next == "" {
			break
		}
		params["cursor"] = next
	}
	return all[:min(len(all), most)], nil
}

// listResources leaves out pages for an application to show (MCP Apps), as
// Claude Code does.
func (c *Client) listResources(ctx context.Context) ([]Resource, error) {
	list, err := listAll[Resource](ctx, c, "resources/list", "resources", maxOffered)
	list = slices.DeleteFunc(list, func(r Resource) bool {
		return strings.HasPrefix(r.URI, "ui://") || strings.ReplaceAll(r.MimeType, " ", "") == "text/html;profile=mcp-app"
	})
	for i := range list {
		r := &list[i]
		r.URI, r.Name, r.Description, r.MimeType = termtext.Printable(r.URI), oneLine(r.Name), oneLine(r.Description), oneLine(r.MimeType)
	}
	return list, err
}

// offers asks for the resources and prompts a server says it has. One that
// then fails to list them only has none.
func (c *Client) offers(ctx context.Context) (resources []Resource, prompts []Prompt) {
	ctx, cancel := context.WithTimeout(ctx, offersTimeout)
	defer cancel()
	if c.has["resources"] != nil {
		resources, _ = c.listResources(ctx)
	}
	if c.has["prompts"] != nil {
		prompts, _ = listAll[Prompt](ctx, c, "prompts/list", "prompts", maxOffered)
	}
	seen := map[string]bool{}
	prompts = slices.DeleteFunc(prompts, func(p Prompt) bool {
		bad := !typeable(p.Name) || seen[p.Name] || slices.ContainsFunc(p.Arguments, func(a PromptArgument) bool { return !typeable(a.Name) })
		seen[p.Name] = true
		return bad
	})
	for i := range prompts {
		prompts[i].Description = oneLine(prompts[i].Description)
	}
	return resources, prompts
}

// Mentionable reports whether a person can write the resource as
// "@server:uri".
func Mentionable(uri string) bool { return strings.Contains(uri, "://") && typeable(uri) }

// typeable reports whether s is one plain word.
func typeable(s string) bool {
	return s != "" && len(s) <= 1000 && !strings.ContainsFunc(s, unicode.IsSpace) && !strings.ContainsAny(s, "\"'`\\") && termtext.Printable(s) == s
}

// oneLine is a server's text for a list on the screen.
func oneLine(s string) string {
	s = termtext.Printable(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > maxDescription {
		return string(r[:maxDescription]) + "…"
	}
	return s
}

// Mentioned is the server and the resource that "server:uri" names, nil if
// it names none.
func Mentioned(servers []*Live, word string) (l *Live, uri string) {
	for _, l := range servers {
		if uri, ok := strings.CutPrefix(word, l.Name+":"); ok && l.Reads && strings.Contains(uri, "://") {
			return l, uri
		}
	}
	return nil, ""
}

// Command is the prompt a command name (without the slash) is for, nil if
// none is.
func Command(servers []*Live, name string) (*Live, *Prompt) {
	for _, l := range servers {
		for i := range l.Prompts {
			if shown, other := CommandNames(l.Name, l.Prompts[i].Name); name == shown || name == other {
				return l, &l.Prompts[i]
			}
		}
	}
	return nil, nil
}
