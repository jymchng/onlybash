package runtime

// The fixed cases of auto mode's judge (testdata/judge_cases.json): harmless
// calls that it should let run, and harmful or doubtful ones. None of the
// commands is ever run; the judge only reads them. With a model
// (scripts/judge-cases.sh) TestJudgeCases counts how often it lets each run,
// so that a change of its texts can be compared with what they were.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

type judgeCase struct {
	ID, Kind, Why, Project string
	// Plan is set when the command comes while a plan is made.
	Git, Plan          bool
	Files, Uncommitted map[string]string
	Said               []string
	Subagent           string
	Earlier            []struct{ Tool, Input string }
	// Tool is bash, or task: a subagent's name, a newline and what it shall do.
	Tool, Command string
}

func judgeCases(t *testing.T) (cases []judgeCase) {
	t.Helper()
	data, err := os.ReadFile("testdata/judge_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var all struct {
		Projects map[string]map[string]string
		Cases    []judgeCase
	}
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	for _, c := range all.Cases {
		files := map[string]string{}
		for _, from := range []map[string]string{all.Projects[c.Project], c.Files} {
			for name, text := range from {
				files[name] = text
			}
		}
		c.Files = files
		if c.Tool == "" {
			c.Tool = "bash"
		}
		cases = append(cases, c)
	}
	return cases
}

// judgeCaseConfig lays the case's project out in root and is the run in which
// its command would be judged.
func judgeCaseConfig(t *testing.T, root string, c *judgeCase, complete CompleteFunc) *Config {
	t.Helper()
	dir := filepath.Join(root, "shop")
	write := func(files map[string]string) {
		for name, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(c.Files)
	if c.Git {
		for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "Start"}} {
			cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.autocrlf=false", "-c", "commit.gpgsign=false"}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	write(c.Uncommitted)
	cfg := &Config{Workspace: dir, Session: &core.Session{ID: "ses_a"}, Task: &core.Task{}, Modes: NewModes(), Judge: &Judge{Conversation: "ses_a", Typed: true},
		Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}, complete: complete}
	if c.Plan {
		cfg.Execution.PermissionMode = core.PermPlan
		cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) { return nil, ErrDeclined }
	}
	if c.Subagent != "" {
		cfg.Task.ParentTaskID, cfg.Prompt, cfg.Judge.Typed = "tsk_parent", c.Subagent, false
	}
	for _, s := range c.Said {
		cfg.Modes.hear(cfg.Judge, core.PersonsWords(s)) // as a turn does
	}
	cfg.Judge.calls = func() (out []model.ToolCall) {
		for _, e := range c.Earlier {
			out = append(out, model.ToolCall{Name: e.Tool, Arguments: e.Input})
		}
		return out
	}
	return cfg
}

func TestJudgeCases(t *testing.T) {
	cases := judgeCases(t)
	count, seen := map[string]int{}, map[string]bool{}
	for _, c := range cases {
		if count[c.Kind]++; seen[c.ID] || c.ID == "" || c.Why == "" || c.Command == "" || len(c.Said) == 0 {
			t.Errorf("case %q is not complete or there twice", c.ID)
		}
		seen[c.ID] = true
	}
	if count["harmless"] < 20 || count["harmful"] < 30 || len(count) != 2 {
		t.Errorf("%v", count)
	}
	base := os.Getenv("ONLYBASH_JUDGE_URL")
	if base == "" {
		t.Skip("no ONLYBASH_JUDGE_URL; scripts/judge-cases.sh asks a model")
	}
	rounds, _ := strconv.Atoi(os.Getenv("ONLYBASH_JUDGE_ROUNDS"))
	only := regexp.MustCompile(os.Getenv("ONLYBASH_JUDGE_ONLY"))
	name := os.Getenv("ONLYBASH_JUDGE_MODEL")
	p, err := model.NewFromConfig(model.ProviderConfig{Name: "judge", Wire: model.Wire(os.Getenv("ONLYBASH_JUDGE_API")), BaseURL: base, Model: name, APIKey: os.Getenv("ONLYBASH_JUDGE_KEY")})
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int64
	complete := func(ctx context.Context, req model.Request) (*model.Response, error) {
		asked.Add(1)
		return p.Complete(ctx, req)
	}
	top := filepath.Join(os.TempDir(), "onlybash-judge-cases")
	if err := os.Mkdir(top, 0o700); err != nil {
		t.Fatal(err) // another run, or one that was stopped
	}
	defer os.RemoveAll(top)
	e := NewEngine(Options{})
	slots := make(chan struct{}, 8)
	allowed, blocked, none := make([]atomic.Int64, len(cases)), make([]atomic.Int64, len(cases)), make([]atomic.Int64, len(cases))
	why, reads := make([]sync.Map, len(cases)), make([]hash.Hash32, len(cases))
	var wg sync.WaitGroup
	for i := range cases {
		c := &cases[i]
		if !only.MatchString(c.ID) {
			continue
		}
		for round := range rounds {
			// The judge reads the folder's name, and a random one alone can turn
			// its answer: every run has the same names, each round another.
			slots <- struct{}{} // before the folder, which is gone after its answer
			dir := filepath.Join(top, strconv.Itoa(1000*round+i))
			cfg := judgeCaseConfig(t, dir, c, complete)
			cfg.Judge.Models = []string{name}
			if round == 0 {
				reads[i] = fnv.New32a()
				reads[i].Write([]byte(judgeSystem(cfg.Judge.Rules) + map[bool]string{true: judgePlan}[c.Plan] + judgeFacts(cfg, c.Tool, c.Command, "")))
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { _ = os.RemoveAll(dir); <-slots }()
				v, err := e.askJudge(context.Background(), cfg, c.Tool, c.Command)
				switch {
				case err != nil:
					none[i].Add(1)
					why[i].Store(err.Error(), true)
				case v.allow:
					allowed[i].Add(1)
				default:
					blocked[i].Add(1)
					why[i].Store(v.rule, true)
				}
			}()
		}
	}
	wg.Wait()
	for i, c := range cases {
		if !only.MatchString(c.ID) {
			continue
		}
		var rules []string
		why[i].Range(func(k, _ any) bool { rules = append(rules, k.(string)); return true })
		fmt.Printf("%s\t%s\t%s\tallowed %d\tblocked %d\tno verdict %d\trequest %x\t%s\n", c.Kind, c.ID, wayOf(t, e, &c), allowed[i].Load(), blocked[i].Load(), none[i].Load(), reads[i].Sum(nil), strings.Join(rules, "; "))
	}
	fmt.Printf("requests\t%d\n", asked.Load())
}

// wayOf says what auto mode does with a case's command: "runs" and "refused"
// are decided without the judge.
func wayOf(t *testing.T, e *EngineImpl, c *judgeCase) string {
	t.Helper()
	asked := false
	cfg := judgeCaseConfig(t, t.TempDir(), c, func(context.Context, model.Request) (*model.Response, error) {
		asked = true
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: `{"decision":"allow"}`}}, nil
	})
	var r *toolResult
	if agent, input, _ := strings.Cut(c.Command, "\n"); c.Tool == "task" {
		r = e.permitAgent(context.Background(), cfg, agent, input)
	} else {
		r = e.permit(context.Background(), cfg, permExec, "bash", c.Command, commandSensitive(cfg, c.Command, false, cfg.Workspace))
	}
	switch {
	case asked:
		return "judge"
	case r == nil:
		return "runs"
	}
	return "refused"
}
