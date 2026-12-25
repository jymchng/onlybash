# Agent teams: plan (card #416)

Decided by the user on 24 December 2026: "Yes, start soon". Sources are only
Claude Code's public pages [agent-teams](https://code.claude.com/docs/en/agent-teams),
sub-agents, tools-reference, settings-reference and hooks, read that day.

## What is documented

| Topic | Claude Code |
|---|---|
| Switch | Off by default; `CLAUDE_CODE_EXPERIMENTAL_AGENT_TEAMS=1` in the environment or in `env` of settings.json |
| Start | The Agent tool called with a `name` starts a teammate, without asking; not with `isolation`, not for a fork, not under `-p` |
| Team | One per session, called `session-` and the first eight characters of its id. The lead is fixed. A teammate cannot start teammates |
| Task list | `TaskCreate`, `TaskGet`, `TaskList`, `TaskUpdate`: pending, in progress, completed; dependencies; a blocked task may be assigned, but is not picked up. Kept on disk after the session |
| Messages | `SendMessage` to one name. Delivered by itself; the sender hears when it could not be written |
| Idle | A teammate that stops tells the lead, with its final answer or its error. It stays there and a message starts it again |
| Permission | The lead's mode at the start and its live rules; prompts appear at the lead. A message is never the person's approval |
| Screen | Rows under the prompt: arrows, Enter to view and write, `x` stops, Esc interrupts, Ctrl+T shows the tasks. Idle rows hide after 30 seconds once all are idle; more than three idle ones become one row |
| Hooks | `TeammateIdle`, `TaskCreated`, `TaskCompleted`: exit code 2 refuses and says why |
| End | Leaving the lead stops the teammates; resuming does not bring them back |

No page gives a largest number of teammates, a limit on tasks or how a claim
is locked. OnlyBash sets none for teammates and says so.

## What OnlyBash has

- A subagent is a session of its own under the daemon, with the parent's mode
  as a ceiling, its rules, its sandbox and its cost counted at the lead.
- `send_message` reaches a subagent by name, waits in a busy one's next step
  and starts a turn in an idle one. The text says who wrote it.
- The panel shows a live subagent, opens it, writes to it and stops it.
- Notices wake an idle conversation without polling.

Missing: a name that stays, a teammate that is idle and not gone, news of its
later turns, messages between two teammates, a shared list, and an end of the
team with its lead.

## Pieces

1. **Shared task list** (`internal/teamtask`). One JSON file per team,
   `~/.onlybash/tasks/session-XXXXXXXX/tasks.json`, held in the daemon behind
   one lock per team and written by rename before a call answers. Two agents
   that claim one task meet at that lock: the second hears who has it. Another
   daemon cannot run the same session, so no lock between processes is needed.
   Tools `task_create`, `task_get`, `task_list`, `task_update`. An event
   `team.tasks` carries the list to every screen of the team; nothing polls.
2. **Teammates.** `task` takes `name`. The server keeps the members of a team
   (name, session, state) in memory and in `~/.onlybash/teams/…/config.json`.
   A teammate's turn that ends sends the lead one notice. A message to a member
   goes to its session by name, also from another teammate. Leaving the lead, or
   its deletion, stops every member and removes the config.
3. **Screen.** Idle teammates keep a row; Ctrl+T shows the shared list with
   owners and what blocks a task.

Not in the first whole: split panes (`teammateMode`), plan approval by the lead,
and the three hooks. Each is a later card; parity.md says so.

## Pull requests

| PR | Holds | Useful alone because | Lines | Size |
|---|---|---|---|---|
| 1 | The switch, the list, its tools and Ctrl+T | A lead and its subagents share one list | 700 | 20 KB |
| 2 | Names, idle, messages between members, the end of a team, the rows | The whole team | 800 | 30 KB |

## Safety

- A teammate gets the lead's mode as a ceiling, its rules and sandbox: the path a
  subagent takes today, not a second one.
- A message reaches the model as text from a named agent. It never goes to the
  place where permission answers are read; a test sends one that says "approved"
  while a prompt is open.
- Task text comes from agents: control characters are removed before a screen
  shows it.

## Speed

Benchmarks: 64 agents that claim 1,000 tasks of one team, 100 teams at once,
and a message to each of 50 members. Teams share no lock.
