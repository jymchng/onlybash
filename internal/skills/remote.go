package skills

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// Remote are the files of a skill that an MCP server has. The server's owner
// wrote them, not the person: its commands do not run and it grants nothing.
type Remote struct {
	// Server is the server's name as in the skill's, before the colon.
	Server string
	// Version changes when any of the files does.
	Version string
	// Files are those beside SKILL.md.
	Files []string
	// Own says that the person set the server up, not a project or a plugin:
	// only then do rules that allow count.
	Own bool
	// Read fetches one of Files, or SKILL.md, and checks it.
	Read func(ctx context.Context, name string) ([]byte, error)
}

// Text is the skill's instructions with the arguments filled in. All of it is
// text for the model, a !`command` too.
func (r *Remote) Text(ctx context.Context, arguments []string, args string) (string, error) {
	data, err := r.Read(ctx, FileName)
	if err != nil {
		return "", err
	}
	_, _, body, err := parse(string(data))
	if err != nil {
		return "", err
	}
	if len(body) > MaxBodyBytes {
		body = body[:MaxBodyBytes] + "\n… (truncated)"
	}
	f := newFiller(args, nil)
	f.names = arguments
	out := ""
	for _, p := range f.parts([]Part{{Text: strings.TrimSpace(body)}}) {
		out += p.Text
	}
	return out, nil
}

// File is one of Files as text.
func (r *Remote) File(ctx context.Context, name string) (string, error) {
	data, err := r.Read(ctx, name)
	switch {
	case err != nil:
		return "", err
	case !utf8.Valid(data):
		return "", errors.New("the file is not text")
	case len(data) > MaxBodyBytes:
		return string(data[:MaxBodyBytes]) + "\n… (truncated)", nil
	}
	return string(data), nil
}

// FromFields sets what the frontmatter that a server sent says of a skill. The
// fields that give a skill something, such as allowed-tools and hooks, are not
// read.
func (s *Skill) FromFields(field func(name string) string) {
	s.Description = oneLine(field("description"), MaxDescriptionLen)
	s.WhenToUse = oneLine(field("when_to_use"), MaxListed-len([]rune(s.Description)))
	s.ArgumentHint = oneLine(field("argument-hint"), MaxDescriptionLen)
	s.Arguments = strings.FieldsFunc(field("arguments"), func(r rune) bool { return !nameRune(r) && r != '-' })
	user, model := field("user-invocable"), field("disable-model-invocation")
	s.UserInvocable = user == "" || strings.EqualFold(user, "true")
	s.ModelInvocable = model == "" || strings.EqualFold(model, "false")
}
