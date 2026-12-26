# A large change in parts (card #443, /batch)

From Claude Code's public documentation only (`code.claude.com/docs/en/`), read on 26 December
2026: `commands`, `agents`, `worktrees` ("Non-git version control"), the changelog. The installed
program was not used and not looked into.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| researches the codebase, 5 to 30 independent units, presents a plan | the same. With fewer than five it says so and offers to do the work without agents |
| "once approved" | the answer "Start"; until then the tool `task` refuses, in every mode, and `spawn_session` and `workflow` refuse for the whole turn |
| one background subagent per unit in an isolated worktree | the same; the worktree does not depend on the model |
| implements, runs tests, opens a PR or reports what happened | the same, under the permission rules |
| needs git or a `WorktreeCreate` hook | the same, said before a model is asked; a repository without a commit counts as none |
| not described: uncommitted files | named before the plan |
| not described: the limit of subagents | a refused start waits until another agent has finished |
| not described: stopping | after a stop no waiting part starts until the person writes or chooses Start again |

## What a real model did

Four things did not hold when only the text asked for them, and are now seen to by OnlyBash:
the question came before any plan was shown; the plan was asked about in the text; the waiting parts
started after all agents had been stopped; a failed agent's worktree was not named, because its error did not say it.
In auto mode the judge refused starts that the person had agreed to, as it does not see the plan: it is now told what Start stands for,
and that a push or a pull request is judged when an agent comes to it.
