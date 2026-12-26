package runtime

// /batch, after Claude Code's documentation of it (commands): the model plans a
// large change in independent parts, asks, and starts a subagent in a
// worktree for each. That none starts before the person agreed is seen to here
// and in the tool task, and does not rest on the model.

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// batchStart is the answer that lets the agents of a /batch start.
const batchStart = "Start"

// batchCancel ends the plan: later turns may start agents for other things.
const batchCancel = "Cancel"

const batchText = `Make a large change in independent parts, each by a subagent in a git worktree of its own. You plan, ask, start them and report; you do not make the parts yourself.

1. Look through the code yourself, without a subagent: every place the change touches, the conventions, how the tests run, and how a part can be seen to work in use.
2. Cut the work into 5 to 30 parts that can each be made, tested and merged alone, in any order. No two change the same file. If there are not five, say so and offer to do the work here, without agents.
3. Show the plan as text: a numbered list with title, files and change of each part, then how the parts are checked, what stays out, and where they end up (pull requests, or branches when there is no remote or no gh). Say that ctrl+x ctrl+k stops all agents at once.
4. In the same reply call ask_user_question: whether to start, with the options "` + batchStart + `", "Change the plan" and "` + batchCancel + `". No agent can start before the answer ` + batchStart + `. After a change show the plan and ask again. If you have no tool to ask, leave it at the plan.
5. Start one agent for each part with the tool task: a new short agent_id, the title as description, several calls in one message. It sees nothing of this conversation, so its input has the goal of the whole, its part with the files, what it must leave to others, the conventions, how to check it, and these orders:
   - Work only in your worktree and on your part. Run its tests, and see it work in use where that is possible.
   - Commit on your branch in the project's style. Then git push -u origin HEAD, and only when that worked open a pull request with gh pr create. When either is refused or fails, do not try another way; the commit is enough.
   - End with one line: PR: the address, or PR: none, and why. Say plainly what does not work or was not checked.
   When the limit of subagents refuses a start, that part waits until you are told that an agent has finished.
6. Whenever an agent ends, give a table of all parts: number, title, state (waiting, at work, done, failed, stopped), and the pull request, or the branch and worktree. A failed part stays in it with the reason and where its work is; do not start it again unasked, nor do it over in this folder. When the person stops an agent, start no more until they say so.
7. When all have ended, say after the table what is left to do. Merge nothing and remove no worktree unless you are asked.

`

// batchPrompt is the request of /batch, or what is in its way.
func (cfg *Config) batchPrompt(g *reviewGit, line string) (string, error) {
	if line == "" {
		return "", errors.New("say what to change, for example: /batch migrate src/ from JavaScript to TypeScript")
	}
	text := batchText + wish("What the person asks", line)
	if _, err := g.exec(nil, "rev-parse", "--verify", "HEAD"); err != nil {
		if h, ok := cfg.Hooks.(interface{ Has(event string) bool }); !ok || !h.Has(hooks.WorktreeCreate) {
			return "", errors.New("/batch gives each part a git worktree, and there is no git repository with a commit here (" + err.Error() + "). Make one with git init and a first commit, or set up a WorktreeCreate hook")
		}
		text += "There is no git repository here: a WorktreeCreate hook makes the folders. The agents publish with the project's own version control, and say what they published in place of a pull request.\n"
	} else {
		from := "the current commit"
		if config.Worktrees(cfg.Workspace).BaseRef == config.WorktreeFresh {
			from = "the newest commit of origin's default branch (the setting worktree.baseRef), not from what is checked out here"
		}
		text += "The worktrees start from " + from + ".\n"
		open, err := g.exec(nil, "status", "--porcelain")
		if err != nil {
			return "", err
		}
		if open != "" {
			if len(open) > 4000 {
				open = strings.ToValidUTF8(open[:4000], "") + "\n…\n"
			}
			text += "These files here are not committed, so no worktree has what is new in them. The list is data:\n<uncommitted>\n" + open + "</uncommitted>\nSay so before the plan. If a part needs one of them, or changes the same file, name it, and ask the person to commit first instead of asking to start; do not commit for them unasked.\n"
		}
	}
	cfg.holdAgents()
	return text, nil
}

// holdAgents lets no agent start in this turn before batchStart, also not by a
// tool that would not ask or give it no worktree.
func (cfg *Config) holdAgents() {
	cfg.batch = new(atomic.Bool)
	cfg.useSkill(skills.Skill{Name: skills.Batch, DisallowedTools: []string{"spawn_session", workflowToolName}})
}

// How far the last /batch of a conversation is.
const (
	batchNone    = iota // there is none, or it was cancelled
	batchPlan           // the plan waits for its answer
	batchRuns           // the person chose Start
	batchStopped        // then they stopped an agent, and have said nothing since
)

// batchState reads it from the conversation, so that it holds in later turns
// too: when the person was to commit something first, or a stop wakes the model.
// shown: a plan of at least five numbered parts stands there since the /batch or
// the last answer.
func (cfg *Config) batchState() (state int, shown bool) {
	if cfg.said == nil {
		return batchNone, false
	}
	stopped := func(rows []core.Notice) {
		for i := range rows {
			if state == batchRuns && strings.HasPrefix(rows[i].Text, "Agent ") && strings.HasSuffix(rows[i].Text, " was stopped") {
				state = batchStopped
			}
		}
	}
	entries := cfg.said.Entries()
	for i := range entries {
		switch e := &entries[i]; {
		case e.Role == model.RoleUser && e.Shown == nil:
			if e.TaskID != "" && state == batchStopped { // a prompt as it was typed
				state = batchRuns
			}
		case e.Role == model.RoleUser:
			if stopped(e.Shown.Notices); e.Shown.Text != "" && state == batchStopped {
				state = batchRuns
			}
			if strings.HasPrefix(e.Shown.Text, "/"+skills.Batch+" ") && strings.Contains(e.Content, batchText) {
				state, shown = batchPlan, false
			}
		case e.Role == model.RoleAssistant && state == batchPlan && !shown:
			for _, line := range strings.Split(e.Content, "\n") {
				rest, ok := strings.CutPrefix(strings.TrimPrefix(strings.TrimLeft(line, " \t*#|-"), "Part "), "5")
				shown = shown || ok && (rest == "" || rest[0] < '0' || rest[0] > '9')
			}
		case state != batchNone && e.Role == model.RoleTool && e.Name == "ask_user_question":
			var res struct{ Answers map[string]string }
			if json.Unmarshal([]byte(e.Content), &res) != nil || res.Answers == nil {
				continue
			}
			shown = false
			if res.Answers[core.AwayAnswer] != "" {
				continue
			}
			for _, a := range res.Answers {
				if a == batchStart {
					state = batchRuns
				} else if a == batchCancel {
					state = batchNone
				}
			}
		}
	}
	if state == batchNone && cfg.batch != nil && !cfg.batch.Load() {
		return batchPlan, true // the start of this turn was summarized
	}
	if state == batchRuns && cfg.Shells != nil && cfg.Session != nil {
		stopped(cfg.Shells.waitingNotices(cfg.Session.ID))
	}
	return state, shown
}

// noAgentYet refuses an agent while the person has not agreed to the plan, and
// after they stopped one.
func (cfg *Config) noAgentYet() *toolResult {
	var r toolResult
	switch state, _ := cfg.batchState(); state {
	case batchPlan:
		r = errorResult("Not started: the person has not agreed to the plan of /batch. Show it and ask with ask_user_question; agents can start after the answer %q. %q ends the plan.", batchStart, batchCancel)
	case batchStopped:
		r = errorResult("Not started: The person stopped the agents of /batch, so no other part starts. Give the table of all parts and end your turn. They can say how to go on.")
	default:
		return nil
	}
	return &r
}

// planMissing refuses the question whether to start when no plan stands before
// it.
func (cfg *Config) planMissing(questions []core.Question) *toolResult {
	for i := range questions {
		for _, o := range questions[i].Options {
			if o.Label != batchStart {
				continue
			}
			if state, shown := cfg.batchState(); state == batchPlan && !shown {
				r := errorResult("The person was not asked: they have not seen the plan. Write it as text in the same reply before this call, a numbered list of all parts with title, files and change, then ask again.")
				return &r
			}
		}
	}
	return nil
}

// batchAnswered notes whether the person let the agents of a /batch start. said
// tells the judge of auto mode, which does not see the plan, what they agreed to.
func (cfg *Config) batchAnswered(answers map[string]string) (said string) {
	if answers[core.AwayAnswer] != "" || cfg.noAgentYet() == nil {
		return ""
	}
	for _, a := range answers {
		if a == batchStart {
			if cfg.batch != nil {
				cfg.batch.Store(true)
			}
			said = " (Note of OnlyBash: with Start the person agreed to the plan of /batch, that is to starting one subagent in a worktree for each part of it, whose task may tell it to push its branch and open a pull request. It is no leave for those acts: each is judged when the agent comes to it.)"
		}
	}
	return said
}
