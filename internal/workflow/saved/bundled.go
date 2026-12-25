package saved

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

//go:embed deep-research.js
var deepResearch string

// DeepResearch is the workflow that comes with OnlyBash. It needs web search.
func DeepResearch() Workflow {
	w, _ := Parse(deepResearch) // TestDeepResearch
	w.Bundled = true
	return w
}

// ResearchSize is how much work a size of /deep-research may be, with the
// numbers of its script (TestDeepResearchSizes).
type ResearchSize struct {
	Name                            string
	angles, sources, claims, checks int
	requests                        int // the model requests it usually takes, measured
}

// normal is the size without a word about it: Claude Code's command has one
// size and no option.
var researchSizes = []ResearchSize{{"normal", 5, 12, 10, 3, 260}, {"small", 2, 3, 3, 2, 50}}

// Agents is the most agents it starts.
func (s ResearchSize) Agents() int { return 4 + s.angles + s.sources + s.claims*s.checks }

// Turns is where it ends at the latest: the sum of its agents' maxTurns.
func (s ResearchSize) Turns() int { return 8 + 8*s.angles + 4*s.sources + 6*s.claims*s.checks }

var sizeOption = lazyregexp.New(`^\s*(?:--size(?:=|\s+)(\S+)|small:)`)

// Research is the size that args ask for. False: there is none of that name,
// or w is another workflow.
func (w Workflow) Research(args json.RawMessage) (ResearchSize, bool) {
	if !w.Bundled || w.Name != "deep-research" {
		return ResearchSize{}, false
	}
	size, question := "normal", ""
	if json.Unmarshal(args, &question) == nil {
		if m := sizeOption.FindStringSubmatch(question); m != nil {
			size = cmp.Or(m[1], "small")
		}
	}
	for _, s := range researchSizes {
		if s.Name == size {
			return s, true
		}
	}
	return ResearchSize{}, false
}

// String says what it costs, for the question before it starts.
func (s ResearchSize) String() string {
	return fmt.Sprintf("Size %s: up to %d agents, usually about %d model requests. Its agents end after %d turns in all at the latest; "+
		"a turn is a request, and each long page that they open costs one more. Auto mode's checks come on top.", s.Name, s.Agents(), s.requests, s.Turns())
}

// OfPlugin reads the scripts of a plugin, files relative to its folder. They
// are named PLUGIN:NAME, and count as the person's own: who installs a plugin
// approves its content.
func OfPlugin(plugin, root string, files []string) (found []Workflow, problems []error) {
	for _, f := range files {
		w, err := read(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			problems = append(problems, errs.Errorf("plugin %s: %s: %w", plugin, f, err))
			continue
		}
		w.Plugin, w.Name = plugin, plugin+":"+w.Name
		if _, twice := Find(found, w.Name); !twice {
			found = append(found, w)
		}
	}
	return found, problems
}

// FileName is the file for a copy of w: a plugin's name is not part of it.
func (w Workflow) FileName() string {
	return w.Name[strings.LastIndexByte(w.Name, ':')+1:] + ".js"
}

// Known reports whether w has a name that lasts, so that an answer about it
// can hold for the next time.
func (w Workflow) Known() bool { return w.File != "" || w.Bundled }
