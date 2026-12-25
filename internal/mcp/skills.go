package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/skills"
)

// Skills over MCP (the extension io.modelcontextprotocol/skills): a server
// lists its skills with the digest of each file. A file is fetched when it is
// used, and used only if it is the one that was listed.

const (
	skillsExtension = "io.modelcontextprotocol/skills"

	maxSkills     = 100 // of one server, as in Claude Code
	maxSkillFiles = 512
	maxSkillBytes = 16 << 20
)

// SkillsRule starts the name that rules for a whole server see for a skill,
// "mcp__server__skills/name" (as ResourceRead).
const SkillsRule = "__skills/"

type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// serverSkill is an entry of skills/list.
type serverSkill struct {
	URI         string                     `json:"uri"`
	Frontmatter map[string]json.RawMessage `json:"frontmatter"`
	Resources   json.RawMessage            `json:"resources"`

	name, version string
	files         map[string]skillFile // by their path from the skill's folder
}

// field is a value of the frontmatter as text, "" for a list or an object.
func (s *serverSkill) field(name string) string {
	raw := s.Frontmatter[name]
	var text string
	var items []string
	switch {
	case len(raw) == 0 || raw[0] == '{':
	case json.Unmarshal(raw, &text) == nil:
	case json.Unmarshal(raw, &items) == nil:
		text = strings.Join(items, " ")
	default:
		text = string(raw)
	}
	return text
}

// check fills in name, version and files, or says why the skill is left out.
func (s *serverSkill) check() error {
	name := s.field("name")
	if !skills.ValidName(name) {
		return errors.New("its name is not valid")
	}
	if strings.TrimSpace(s.field("description")) == "" {
		return errors.New("it has no description")
	}
	folder, ok := strings.CutSuffix(s.URI, "/"+skills.FileName)
	if !ok || folder[strings.LastIndexByte(folder, '/')+1:] != name {
		return errs.Errorf("its address is not that of %s in a folder of its name", skills.FileName)
	}
	var list []skillFile
	if json.Unmarshal(s.Resources, &list) != nil {
		return errors.New("its files have no digests, so nobody could tell when they change")
	}
	if len(list) > maxSkillFiles {
		return errs.Errorf("it has more than %d files", maxSkillFiles)
	}
	s.files = map[string]skillFile{}
	total := int64(0)
	for _, f := range list {
		rel, ok := strings.CutPrefix(f.URI, folder+"/")
		digest, is := strings.CutPrefix(f.Digest, "sha256:")
		if sum, err := hex.DecodeString(digest); !ok || !is || err != nil || len(sum) != sha256.Size || f.Size < 0 || !typeable(rel) {
			return errors.New("its list of files is not valid")
		}
		if total += f.Size; f.Size > maxSkillBytes || total > maxSkillBytes {
			return errs.Errorf("it is larger than %d MB", maxSkillBytes>>20)
		}
		s.files[rel] = f
	}
	if _, ok := s.files[skills.FileName]; !ok {
		return errs.Errorf("its list of files has no %s", skills.FileName)
	}
	h := sha256.New()
	for _, rel := range s.names() {
		fmt.Fprintf(h, "%s\n%s\n", s.files[rel].URI, strings.ToLower(s.files[rel].Digest))
	}
	s.name, s.version = name, hex.EncodeToString(h.Sum(nil))
	return nil
}

func (s *serverSkill) names() []string {
	names := make([]string, 0, len(s.files))
	for rel := range s.files {
		names = append(names, rel)
	}
	slices.Sort(names)
	return names
}

// listSkills asks a server that says it has skills for them. Of two with one
// name the first counts.
func (c *Client) listSkills(ctx context.Context) (list []serverSkill, problems []string) {
	var ext map[string]json.RawMessage
	if json.Unmarshal(c.has["extensions"], &ext) != nil || ext[skillsExtension] == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, offersTimeout)
	defer cancel()
	seen := map[string]bool{}
	left := func(s *serverSkill, why error) {
		if len(problems) < maxSkills {
			problems = append(problems, oneLine(s.field("name")+": "+why.Error()))
		}
	}
	n := 0
	err := c.listAll(ctx, "skills/list", "skills", func(raw json.RawMessage) (bool, error) {
		if n++; n > maxOffered {
			return false, nil
		}
		var s serverSkill
		if err := json.Unmarshal(raw, &s); err != nil {
			return false, err
		}
		if err := s.check(); err != nil {
			left(&s, err)
		} else if seen[s.name] {
			left(&s, errors.New("another skill of this server has the same name"))
		} else if len(list) == maxSkills {
			left(&s, errs.Errorf("only the first %d skills of a server are offered", maxSkills))
		} else {
			seen[s.name] = true
			list = append(list, s)
		}
		return true, nil
	})
	if err != nil {
		problems = append(problems, oneLine("the skills could not be listed: "+err.Error()))
	}
	return list, problems
}

// offeredSkills are the server's skills as a run has them.
func (l *Live) offeredSkills(e *Entry) (out []skills.Skill) {
	server := sanitize(l.Name)
	for i := range l.skills {
		s := &l.skills[i]
		sk := skills.Skill{Name: server + ":" + s.name, Scope: skills.ScopeMCP, Source: l.Name}
		sk.FromFields(s.field)
		sk.Remote = &skills.Remote{Server: server, Version: s.version, Own: e.Scope != ScopeProject && e.Scope != ScopePlugin,
			Files: slices.DeleteFunc(s.names(), func(rel string) bool { return rel == skills.FileName }),
			Read:  func(ctx context.Context, name string) ([]byte, error) { return l.readSkill(ctx, s, name) }}
		out = append(out, sk)
	}
	return out
}

// errSkillChanged is the answer for a file that is not the listed one. The
// server is asked for its list again before the next run.
var errSkillChanged = errors.New("the server has another version of it than it listed, so it is not used. The next prompt gets the new list")

// readSkill fetches a file of the skill and checks it.
func (l *Live) readSkill(ctx context.Context, s *serverSkill, name string) ([]byte, error) {
	f, ok := s.files[strings.TrimPrefix(name, "./")]
	if !ok {
		return nil, errs.Errorf("the skill has no file %q (it has: %s)", name, strings.Join(s.names(), ", "))
	}
	var res struct {
		Contents []struct {
			URI, Text string
			Blob      *string
		}
	}
	if err := l.call(ctx, "resources/read", map[string]any{"uri": f.URI}, &res); err != nil {
		return nil, err
	}
	for _, c := range res.Contents {
		if c.URI != f.URI {
			continue
		}
		data := []byte(c.Text)
		if c.Blob != nil {
			var err error
			if data, err = base64.StdEncoding.DecodeString(*c.Blob); err != nil {
				return nil, err
			}
		}
		sum := sha256.Sum256(data)
		if int64(len(data)) != f.Size || !strings.EqualFold("sha256:"+hex.EncodeToString(sum[:]), f.Digest) ||
			f.URI == s.URI && !s.describes(string(data)) {
			break
		}
		return data, nil
	}
	l.client.changed.Store(true)
	return nil, errSkillChanged
}

// describes reports whether the frontmatter of the document is the listed one:
// the same fields, and the same text where it is text.
func (s *serverSkill) describes(doc string) bool {
	meta, _, err := frontmatter.Split(doc)
	if err != nil || len(meta) != len(s.Frontmatter) {
		return false
	}
	plain := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	for k, raw := range s.Frontmatter {
		v, ok := meta[k]
		var text string
		if !ok || json.Unmarshal(raw, &text) == nil && plain(text) != plain(v) {
			return false
		}
	}
	return true
}
