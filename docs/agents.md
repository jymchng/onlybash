# Agent files

A Markdown file describes a subagent: when to use it, its instructions, and
what it may do. Claude Code's files load unchanged where the fields mean the
same.

```markdown
---
name: reviewer
description: Reviews a change for bugs. Use after a substantial edit.
tools: Bash, WebFetch
disallowedTools: Bash(git push *)
model: inherit
effort: high
permissionMode: plan
---
You review code. Report only defects you can explain…
```

The model sees each name and description in the `task` tool and decides when to
use one; you can also name it (`@` offers agent files in the TUI).

## Built in

Two subagents come with OnlyBash, as in Claude Code:

- **Explore** finds files and searches code. The model says how thorough it should
  be: quick, medium or very thorough.
- **Plan** reads the code and designs how to make a change.

Both only read ([plan mode](configuration.md#permissions), whatever the mode of the
conversation), work in the conversation's folder and not in a worktree, and start without
your and the project's instruction files, which keeps them quick. They run on the
conversation's model, also with `ONLYBASH_SUBAGENT_MODEL` alone, unless the [call names another](#model); Explore runs on the newest Opus when
the conversation runs on Fable and the provider has one.

An agent file or `--agents` entry named `Explore` or `Plan` takes its place, with its own
`model`. The rule `Agent(Explore)` under `permissions.deny` refuses one,
`ONLYBASH_DISABLE_EXPLORE_PLAN_AGENTS=1` removes both.

## Where files are read

`*.md`, up to 3 folders deep, in this order. The first file of a name wins, so a
repository cannot replace your own agent. (Claude Code puts the project first.)

1. `.onlybash/agents/` and `.claude/agents/` in the folder of the managed settings: [the administrator's](skills-and-mcp.md#from-the-administrator)
2. `~/.onlybash/agents/`
3. `~/.claude/agents/`
4. `<project>/.onlybash/agents/`
5. `<project>/.claude/agents/`
6. the same two in each folder above, up to the top of its repository: the nearest first
7. the same two in each folder of `--add-dir` and `/add-dir`, under [these conditions](skills-and-mcp.md#skills-of-added-folders)
8. `agents/` of each [plugin](plugins.md) that is on, named `plugin:name`

So a conversation that starts in `apps/web` has the agents of the whole repository. A
folder above counts under the same conditions as [its skills](skills-and-mcp.md): never beyond the
repository, and in a home folder that is kept in git only the starting folder.

At most 200 files of 64 KiB per folder; links may not lead out of the folder
(for a project: out of the project). A bad file is skipped, and starting an
agent of its name fails with the reason. `onlybash doctor` and
`GET /v1/agent-definitions` list bad files. The list the model sees is fixed
for a run; the file itself is read when the agent starts.

Agent files are not read with `--bare`, by a shared server, or with
`"agentDefinitions": false` in your settings. `--setting-sources` limits them to
your folders (`user`) or the project's (`project`); the administrator's always count.

### What the list costs

The model gets the name and the description of every agent with every request: that is
how it knows when to use one. 40 agents with descriptions of 500 characters are 20 KB,
about 5,100 tokens; a provider with prompt caching reads them from the cache after the
first request. Up to 60,000 bytes (about 15,000 tokens) every description is sent. The agents after that
are sent by name only, and `onlybash doctor` tells you so. Keep descriptions
short, and put details below the header: that part is read only when the agent runs.

## From the command line

`--agents` defines agents for one conversation; nothing is saved.

```bash
onlybash --agents '{"reviewer": {"description": "Reviews a change", "prompt": "Look for bugs.", "tools": ["Read", "Grep"]}}'
onlybash -p --agents ./agents.json "Review my changes"
```

Each key is a name; `prompt` is what is the body in a file, and may be empty. The other
fields are those below; `tools` and `disallowedTools` are a list or text. They only
narrow, like an agent file. They go before files of the same name, and count with
`--bare`, `--setting-sources` and `"agentDefinitions": false` too. A path works only
with `-p`. OnlyBash does not start with a definition it cannot read, and names each
problem; it warns about a field without effect. `color` is ignored.

## A whole conversation as an agent

`onlybash --agent reviewer`, also with `-p` and `--bg`, starts a conversation that runs as
that agent itself, and `"agent": "reviewer"` in the settings does so for every new one.
`--agent` wins; `--agent ""` starts without the setting's. A plugin's agent also goes by
its name without the plugin's, when only one has it. `Explore` and `Plan` work too. The
header shows `@reviewer`, `/status` the row "Runs as".

- **Instructions.** The body takes the place of the normal system prompt, as with
  `--system-prompt`, which wins. The instruction files still load.
- **Limits.** `tools`, `disallowedTools` and `hooks` hold in every turn, after `--resume`
  and `/clear` too, and bind the subagents it starts. `Agent(worker, scout)` in `tools`
  lets it start only these. An agent that only reads cannot be let out by another
  permission mode.
- **What it begins with.** `model`, `effort` and `permissionMode`, unless an option says
  otherwise, and you can change them. The mode only goes down: a file cannot take you from
  `plan` to `auto`.
- **`initialPrompt`** is sent as the first prompt, before yours.
- `skills`, `memory` and `mcpServers` work as for a subagent. `maxTurns`, `omitClaudeMd`,
  `autoCompactWindow`, `experimental`, `isolation` and `color` have no effect.

A conversation keeps its agent; `--agent` with `--resume` is not used, and OnlyBash says so.
The file is read for each turn. If it is gone or cannot be read, the turn fails with the
reason instead of running without the limits. A name that does not exist stops the start
and lists those that do. A file of the project, and the setting `agent` in the project's
files, count only in a git repository you [trust](configuration.md).

`--agent` still takes an agent of the server, by id or name. When a file has the name too,
the file is used and OnlyBash tells you the other's id.

## Fields

| Field | Effect |
| --- | --- |
| `name` | required: letters, digits, `-`, `_`; at most 256 |
| `description` | required; shown to the model, up to 1,536 characters. See [What the list costs](#what-the-list-costs) |
| `tools` | the only tools it gets, of those its parent has. `mcp__server`, `mcp__server__tool` and a trailing `*` work. Leave it out for all of the parent's. |
| `disallowedTools` | tools or rules such as `Bash(git push *)` to refuse, or a glob for tool names (`Web*`, `mcp__*`); `BashUnsandboxed` for commands outside the sandbox only |
| `permissionMode` | a limit, never a grant: the stricter of this and the parent's mode |
| `model` | see below |
| `effort` | `low`, `medium`, `high`, `xhigh`, `max` or [a level of your own](configuration.md#a-level-of-your-own); see [below](#effort) |
| `isolation` | `worktree` or `none`, when the call does not say |
| `maxTurns` | the agent stops after so many turns. Its answer is then marked as partial and has its last words; a message lets it go on, with the same limit again. Not a number above 0: the file is invalid |
| `autoCompactWindow` | a number of tokens from 100000: the agent is [compacted](configuration.md#context-output-cap-prompt-caching-compaction) in this window when it is smaller than the one it would have. Another value has no effect and is named |
| `experimental` | a map; of it `cacheTtl`, `5m` or `1h`: how long the provider keeps the agent's prompt, instead of `promptCacheTTL`. Not from `--agents` |
| `skills` | names of skills whose text the agent starts with, at most 32. Not those with `disable-model-invocation`. It can load others itself |
| `omitClaudeMd` | `true`: it starts without your and the project's instruction files. The list of [nested ones](configuration.md) stays |
| `memory` | `user`, `project` or `local`: [notes of its own](#notes-of-its-own) |
| `mcpServers` | names of [MCP servers](skills-and-mcp.md) that are configured and approved: the agent has them also when `tools` does not name them. Or [servers written out](#servers-of-its-own), for this agent only |
| `color` | `red`, `blue`, `green`, `yellow`, `purple`, `orange`, `pink` or `cyan`: its mark and name in the agent panel |
| `initialPrompt` | the first prompt of a [conversation that runs as the agent](#a-whole-conversation-as-an-agent); not for a plugin's agent |
| `background` | `true`: the conversation never waits for it. Every agent works so here, with the field or without; only a [skill](skills-and-mcp.md#a-skill-in-a-subagent) can wait for its agent |
| any other | accepted with a warning |

For a subagent the body is placed before the normal system prompt (at most 32 KiB). `Agent(a, b)` in its `tools` counts as `Agent`. A `tools`,
`disallowedTools` or `permissionMode` that cannot be read makes the file
invalid. A name in `disallowedTools` that no tool has refuses nothing; OnlyBash
[says so](configuration.md#permissions) with the likely right spelling.

**Only narrower.** An agent file cannot give a tool its parent lacks or widen a rule. The one thing it
can add is a [server of its own](#servers-of-its-own). Its [hooks](configuration.md#hooks) run only when you approved the file. Its limits also bind the agent's own subagents, and such an
agent is not offered `spawn_session`, which starts [conversations of their own](configuration.md#sessions-that-the-agent-starts).

**Commands outside the sandbox.** With the [command
sandbox](configuration.md#leaving-the-sandbox) on, `disallowedTools:
BashUnsandboxed` keeps every command of the agent inside it, and
`BashUnsandboxed(git push *)` only those that match; both still run inside.
`Bash(git push *)` refuses the command inside and outside. This holds in every
mode, bypass included, and over your own `BashUnsandboxed` allow rules. With the
sandbox off nothing is outside it, so `BashUnsandboxed` refuses nothing. Patterns
match the command's text, as `Bash(…)` patterns do; `BashUnsandboxed` without a
pattern has no such gaps.

**Read-only agents.** OnlyBash reads files with `bash`. An agent whose tools
include `Read`, `Grep`, `Glob` or `LS` but not `Bash`, `Edit` or `Write` gets
`bash` limited to read-only commands; `Read` also gives it `view_image`. One with `Edit` or `Write` but no `Bash`
cannot start: add `Bash`. `disallowedTools: Edit, Write` alone does not stop
`bash` from changing files; use `permissionMode: plan`.

### Servers of its own

`mcpServers` can describe a server, as in `.mcp.json`, beside the names of configured ones:

```markdown
---
name: browser-tester
description: Tests a page in a real browser
mcpServers:
  - playwright:
      type: stdio
      command: npx
      args: ["-y", "@playwright/mcp@0.0.41"]
  - github
---
```

`playwright` starts with this agent and has its tools as `mcp__playwright__…`; your conversation and
other agents do not get them. It ends with the last agent that uses it. In a [conversation that
runs as the agent](#a-whole-conversation-as-an-agent) it stays, like a configured server. It takes
the place of a configured server of the same name. When the parent may use only some tools,
the agent does not get those of the server either.

| The file is | Its servers |
| --- | --- |
| your own (`~/.onlybash/agents`, `~/.claude/agents`), or `--agents` | start |
| the project's | start once you approved them |
| a plugin's | never start; a plugin has its servers in `.mcp.json` |

**Approving one.** A server in a project's file is listed as `agent:AGENT:SERVER` in `/mcp` and
`onlybash mcp list`, and its agent works without it until you approve it, and is told what it waits for:

```sh
onlybash mcp get agent:browser-tester:playwright      # what it would run
onlybash mcp approve agent:browser-tester:playwright  # deny takes it back
```

The approval is for this agent and for what the server is now, like that of a [project
server](skills-and-mcp.md#mcp-servers): after a change you are asked again. The settings that approve servers of
`.mcp.json`, `enabledMcpjsonServers` and `enableAllProjectMcpServers`, do not count here.

`allowedMcpServers` and `deniedMcpServers` hold for these servers too, by the name in the file. With
`--strict-mcp-config` only those of `--agents` start. One that cannot be read or may
not start is named in a warning, and the agent works without it. A server that signs in with
OAuth has to be in the MCP configuration, with only its name in the file.

## Notes of its own

With `memory` an agent has notes that stay from one conversation to the next: an index, `MEMORY.md`,
and a file for each note, in the folder Claude Code uses:

| Value | Folder |
| --- | --- |
| `user` | `~/.claude/agent-memory/NAME/` |
| `project` | `.claude/agent-memory/NAME/`, to commit |
| `local` | `.claude/agent-memory-local/NAME/`, not to commit |

It starts with the index and reads and changes the notes with the tool `auto_memory`; the project's
own notes it does not get. The limits are those of the [project's notes](configuration.md#learned-notes). In a worktree the folder is still that of the main
checkout. A read-only agent (`permissionMode: plan`) reads its notes and cannot change
them. With auto memory [off](configuration.md) there are none. An agent file
of a repository gets `memory: user` only when you trust the repository, and a link in the
project that leads elsewhere is not followed.

## Model

A subagent runs on the first of these, as in Claude Code:

1. the `model` that the call names. Say it in your own words: "have a cheap model look
   through the logs". The model is told not to take one that costs more unless you ask for it;
2. the file's `model`;
3. `ONLYBASH_SUBAGENT_MODEL`;
4. the model of the conversation or agent that starts it.

`/tasks` names the model in the subagent's row, and the first line of its page does too. A
subagent keeps its model when it goes on later.

What a model can be called:

- `inherit`: the model of the conversation or agent that starts it. Without a `model`, the next in that order counts.
- A name in your `agentModels` setting, for example
  `"agentModels": {"haiku": "openrouter/some-small-model"}`: its value.
- `haiku`, `sonnet`, `opus` or `fable`: the newest of that family in the `/model` list
  of the parent's provider. In a call it is the parent's own model if that is of the family. With the `anthropic` provider, `ANTHROPIC_DEFAULT_HAIKU_MODEL`
  and its like name it instead, for a gateway with names of its own.
- The name of a model in that list.
- `provider/model`: in your own files, any configured provider; in a project's
  files and in a call, only the parent's provider.
- Anything else, or a model `availableModels` leaves out: `ONLYBASH_SUBAGENT_MODEL`,
  else the parent's model, with a warning in the log.

To run **every** subagent, teammate and workflow agent on one model, whatever the call or
the file names, set `ONLYBASH_SUBAGENT_MODEL` and `ONLYBASH_SUBAGENT_MODEL_FORCE=1`, for example in
`env` of `~/.onlybash/settings.json`. With the second alone they run on the conversation's
model. A copy of the conversation ([`/subtask`](tui.md#fork-and-subtask)) keeps the conversation's.

To forbid a model, or be asked before a subagent takes it, write a
[rule](configuration.md#permissions) such as `Agent(model:opus)` under `deny` or `ask`.

## How many at once

At most 64 subagents of one conversation run at the same time, 32 on a computer with 4 GB
of memory or less. Subagents of subagents count too. Over the limit a new one is refused
with `Concurrent subagent limit reached`, and the model can start it when another has finished. With [ultracode](workflows.md#ultracode) on there is no limit.
`ONLYBASH_MAX_CONCURRENT_SUBAGENTS` sets another number; run `onlybash restart` after a change.

When the provider limits the rate, they wait together: one asks again when the wait is over, and the others
follow in turn, those that have waited longest first.

`/subtask`, a skill that runs in a subagent and a finished subagent that goes on count, but are
never refused. The agents of [workflows](workflows.md), which have a limit of their own, and
[teammates](#agent-teams) do not count.

A subagent that starts others waits for their answers before it gives its own. All of them run as long as
they need.

A subagent that fails or is stopped leaves what it changed in its worktree, and the conversation is
told where. If git can make no worktree for one, as on a full disk, it works in your folder, and a line
in the conversation says so. For a large change in many parts there is [`/batch`](skills-and-mcp.md#batch).

## Writing to a finished one

A finished subagent keeps what it knows. When the model writes to it with `send_message`, it goes on, in its
worktree, which is made again if it was removed because nothing had changed. The answer comes back to the
conversation like the first one, and what it costs counts in the budget of the turn that wrote.

A message that reaches a subagent while it gives its answer is answered, too: the conversation gets both answers.

A subagent that is written to again keeps its place: one that could start no more agents, since it was three deep,
still cannot.

If several subagents have the same name, a message to that name is refused, and the model is told the
session of each to choose from.

## Subagents that write to each other

The subagents of a conversation reach each other with `send_message`, wherever they stand below it, by the name
in their row, and the main conversation as `main`. A new one is told who else is at work. One at work reads
a message before its next step. A finished one goes on, and its answer goes to the subagent that wrote.
The agents of a [workflow](workflows.md) and your `/subtask` are left out; [teammates](#agent-teams) have
their own way. A subagent of another conversation is not reached, by its name, its id or its
[control socket](control-socket.md): write to that conversation, which can pass it on.

A message gives no permission. It is marked as the words of another subagent, not yours:

- who reads it keeps its own permission mode, tools and sandbox;
- one at work in a looser mode than the one that wrote refuses the message, as between two conversations. Only
  the agent that started it reaches it then;
- a turn that a message starts, in a finished subagent or in the main conversation, runs in no looser mode than the one
  that wrote, and so do the turns that follow by themselves until you write, also when the message came at the end of a turn and starts the next one;
- this holds towards the agent that started the writer, too. What it hears in any case is how its subagents end: that
  starts a turn in its own mode, if no message has limited it since you wrote last;
- one that you or its own agent stopped does not go on for another subagent;
- auto mode's check does not count it as something you asked for.

Two that only answer each other are stopped after 10 messages in a row. Work in between, any other tool, begins the
count anew, up to 100 messages that led to one another. This holds between subagents and between the main
conversation and a subagent. The conversation then says who was stopped and why; both still finish their own task.
Your next message begins both counts anew. The counts are kept in memory: they also begin anew when the daemon
starts again.

A command of an agent that runs `onlybash msg` has the same limits as `send_message`, see
[control sockets](control-socket.md#protocol). It is no work in between. `onlybash -p --resume` from such a command
starts no turn in a subagent, which would not have its tools and limits.

## Effort

A subagent's reasoning effort is the first of:

1. `ONLYBASH_EFFORT_LEVEL`;
2. the level the model gives with the call, which it does when you ask for one ("have
   an agent at low effort look for …");
3. the `effort` of the agent file, or of the skill that runs in the subagent;
4. what was chosen in one of these ways for the agent that started it, or the `effort` of a
   skill in this turn;
5. `ONLYBASH_SUBAGENT_EFFORT`, also for the agents of workflows, but not for teammates and
   skills;
6. the conversation's level, if the subagent runs on the same model. On another model the
   provider's default counts.

When the model writes to a finished subagent, it goes on at the same level.

## What a report may hold

A subagent reads files and pages that nobody looked at, and its report can repeat a text that was written to
steer the conversation. Before the agent that started it reads the report:

* a backslash breaks up what imitates the conversation: `<system-reminder>` and the like become
  `<\system-reminder>`, a line that starts with `Human:` or `Assistant:` starts with `\Human:`;
* a line before the report names such tags and mentions of permission settings, as `bypassPermissions` or
  `--dangerously-skip-permissions`.

Nothing is left out, and nothing is judged. What the report asks for still goes through your permission rules. The same
holds for the answers of teammates and of sessions the agent started.

## Agent teams

Off by default, as Claude Code's. Turn them on with
`ONLYBASH_EXPERIMENTAL_AGENT_TEAMS=1` in the environment or in `env` of
`~/.onlybash/settings.json`, then run `onlybash restart`.

A conversation and the subagents it starts then share **one task list**
instead of each writing its own (`todo_write`). A task is pending, in progress
or completed, may have an owner, and may wait for other tasks.

- An agent claims a task by setting it in progress. Only one can: the next one
  is told who has it.
- A task that waits for unfinished ones cannot be claimed. The main
  conversation (`lead`) may still give it to an agent, and may change any task.
- What a subagent had not finished when it failed or was stopped is free again.
- The list stands above the prompt with the owners and what each task waits
  for, also between turns while something is left. `Ctrl+T` hides and shows it.

### Teammates

When the main conversation gives an agent a `name`, the agent becomes a
**teammate**. When it is done it is idle, not gone: the lead hears its answer,
and a message to its name starts it again with all it knew. Ask for them in
words: "Start two teammates, ann for the parser and bob for its tests."

- **Messages.** The lead and its teammates write to each other by name
  (`send_message`). One that works reads a message before its next step, an idle
  one starts on it. A message from an agent never answers a permission prompt.
- **What it may do.** A teammate works in your folder, without a worktree, under
  the lead's rules, sandbox and permission mode. If the lead's mode gets
  stricter, a teammate's next turn is, too. Its prompts appear at the lead.
- **Cost.** All it spends counts to the conversation, and
  `defaultSessionBudgetUsd` holds for the team as a whole.
- **You.** Each has a row under the prompt: `↓` selects, `Enter` opens it so that
  you can read and write to it, `x` stops its turn. Idle ones leave the panel 30
  seconds after the last agent stopped, and stay within reach of a message. More
  than three idle ones share a row; `Enter` opens it, `Esc` closes it.
- **The end.** Leaving the conversation, `/clear` or deleting it stops every
  teammate with what it started. If a turn of the lead goes on without its
  terminal, the team ends after that turn. `--continue` does not bring the
  teammates back. If the daemon stopped while one worked, the lead is told, with
  the session to write to so that it goes on as a plain subagent.

A teammate can start plain subagents, but no teammates. With `-p`, or with
`isolation`, an agent with a name is a plain subagent.

Two limits are OnlyBash's own: a team has at most 32 teammates, and its agents
can send 200 messages before you write to the lead again.

The [hooks](configuration.md#hooks) `TaskCreated`, `TaskCompleted` and `TeammateIdle` can keep a teammate working.

Two things are left out on purpose: split panes (`teammateMode`), since every teammate has its own view in the
one window, and plans of teammates that the lead approves, since a plan is for a person to approve. There is no
`teams/…/config.json`: `send_message` without a name lists the members. A lead in
`dontAsk` mode has teammates in `dontAsk` mode, not in Manual.

### Where the list is

The list is kept in `~/.onlybash/tasks/<session id>/tasks.json` after the
session, and is there again with `--continue`. Claude Code names the folder
after the first eight characters of the id; OnlyBash uses the whole id, because
its ids begin with the time.
