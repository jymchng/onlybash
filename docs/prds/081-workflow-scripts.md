# PRD-081: Workflow scripts

Status: in progress · Wave: — · Depends on: PRD-018 (goal-max is another kind of workflow, in Go), PRD-036 · Enables: —

Card P22. The product owner decided on 2026-12-24 that workflows made for Claude Code are to run here, with a JavaScript engine in
the program and a larger size budget for it. Sources, read on 2026-12-25: [workflows](https://code.claude.com/docs/en/workflows.md) (W),
the Workflow tool in the [Agent SDK reference](https://code.claude.com/docs/en/agent-sdk/typescript.md#workflow) (T) and the
[changelog](https://code.claude.com/docs/en/changelog.md) (C).

## Problem

A person can start agents, but an order of work of their own lives only in a prompt, and the model follows it as it likes. The
answers of all agents fill the conversation. Claude Code's saved workflows (`.claude/workflows/*.js`) do nothing here.

## Parts

1. **The engine**: `internal/workflow/script`.
2. **Running one**: the tool, `/NAME`, approval, budget, the progress view, stopping. For its use see [workflows.md](../workflows.md).
3. **Going on**: pausing, resuming, saving, restarting an agent.
4. **More sources**: plugins, `/deep-research`, ultracode.

## The language

| Claude Code | Source | OnlyBash |
| --- | --- | --- |
| `export const meta = {…}` first, only literal values, with `name` and `description`; `phases` if wanted | W | The same. `ReadMeta` reads it without running anything. A name is up to 64 letters, digits, `-`, `_`, `.` |
| Plain JavaScript with top-level `await` and `return` | W | The same (goja: ES2023 for the most part) |
| `agent(prompt, options)`: an answer, or JSON for a `schema`; `null` when it was stopped | W | The same. Options passed on: `label`, `model`, `schema`, `stallMs` (W); `agentType` and `isolation` are in no source and are our guess |
| `pipeline(items, fn)`, `parallel(tasks)`: a failure becomes `null`, up to 4,096 items | W | The same, and the reason of each failure is logged. `parallel` takes functions (C) and also promises. More functions after `fn` run one after the other: in no source |
| `phase()`, `log()`, `args` | W | The same; 1,000 of each, up to 4 KB; more are dropped |
| `Date.now()`, `Math.random()`, `new Date()` throw | W | The same, and `Date()` |
| `import()` fails before the run | W | The same |
| 1,000 agents a run, 16 at once | W | The same |

## A process of its own

The engine is this program, started again with `__workflow-engine`. The reason is measured, with goja's own interrupt set to 3
seconds: an endless loop ended, but a bad regular expression and a sort of 30 million numbers were still running after 20 seconds,
because the interrupt does not reach built-in functions. goja also has no limit of memory. Inside the daemon either would take all
sessions along.

- **It gets nothing:** an empty environment, an empty folder, and no open file but the three pipes. The script finds no file, network,
  process or Go object. goja's parser would open the file that a `sourceMappingURL` names; that is off.
- **Raw memory is taken away:** no `ArrayBuffer`, `DataView` or typed arrays (`Uint8Array`…). Both critical holes known in goja were there.
- **It is not a sandbox against a hole in goja.** The process has the rights of the person who runs OnlyBash. That is why a script needs an
  approval before it runs.
- **It can say six things**, a line of JSON each: start an agent, phase, log, idle, done, error. The daemon checks the kind, order,
  number and length of each and ends an engine that breaks a rule.
- **Time:** 30 seconds of computing without waiting for an agent. The engine says when it is idle, and the clock stops only if no
  result is on its way. On Linux and macOS the system also ends it after 10 minutes of CPU time in all.
- **Memory:** 512 MB. The engine measures itself every 50 ms; on Linux the system refuses more than twice that, and the daemon
  watches too. **On macOS and Windows one very large piece can be made before the engine notices.**
- **Its end:** with the run's context (turn, session or daemon), by killing its process group. If the daemon dies, the engine's
  input ends, and it does too.
- At most 4 scripts at once in a daemon.
- **On Linux it gives up its rights** once it has read its start, for good and in all its threads: Landlock without an exception takes
  every file (and TCP from kernel 6.7 on), and a seccomp filter refuses every system call that Go's runtime and two pipes do not need,
  so no file, program, socket or signal to another process. A hole in goja is then no way to the person's files. Where the kernel lacks
  one of the two, the engine goes on without it and the daemon's log says so once. **macOS and Windows have no such step yet**:
  there the engine has the person's rights, and only goja keeps a script from them.

Another program could take the engine's place, as only the messages (`messages.go`) tie the two together.

## Starting one

| Rule | Why |
| --- | --- |
| Only the conversation starts a workflow, never its subagents | One question, one place to stop it |
| The question has the whole script, the input, and how many agents may start | The person decides about what will run, not about a summary. The script that was shown is the one that runs, whatever the file says by then |
| A file of a repository asks in every mode, bypass too, until its content was allowed; `-p` refuses it | As with hooks in OnlyBash: cloning a repository must not start anything. Claude Code asks for no such thing |
| Auto mode asks before the first workflow, then the judge decides | W |
| Agents go through the same delegator as the `task` tool, with the conversation's mode, rules and ceilings. A script has no option for the mode | A script never widens anything |
| `agent()` works in the conversation's folder unless `isolation: 'worktree'` | W |
| An answer that does not fit the `schema` after the reminders fails the call | W |

## What it may cost

Each reply of each agent, and of agents that those start, is counted when it arrives: against the limits of the turn that started the
run (money, tokens, time), also when that turn is over, and against the limit of the session. At the limit the run and its agents stop.
A model without a known price counts tokens only, as everywhere.

## Going on from a run

A script has no input but its `args` and the answers of its agents, and no clock or random numbers. So the same answers in the same order
lead to the same calls. A run keeps each answer in the order in which the script got it, with a hash of the call's prompt and options. A new
run with them gives them out in that order; a call whose hash differs drops all from it on (W). An answer whose call does not come, because
an agent before it failed and now works again, holds up nothing: when the script waits for something else, the next one goes out.

Script and answers lie in `tool-output/RUN_ID/` of the conversation, at most 64 MB. The agent may read them. Someone who changes them
can change what the script hears, not what it may do: the script that runs is always the one that was asked about. `scriptPath` reads only
what the agent may read, and a file outside that folder counts as the repository's: it asks in every mode.

W restarts an agent that is silent for 10 minutes. OnlyBash does not: the model's stream has a watchdog of its own, which repeats the one
request and not the whole work.

## Plugins, /deep-research, ultracode

A plugin's scripts count as the person's own, as its skills do: installing it approves its content, and its review names the files. They
still ask as every workflow does. The one that comes with OnlyBash is ours, written from what W says that Claude Code's does.

Ultracode is a line in the block about the state of the conversation (PRD-044), so switching it does not change the cached start of the
request; when it goes off the model is told, because the earlier line is still there. The keyword is a note behind that one prompt, set by
the terminal: only it knows what was typed. A prompt with the keyword waits for the running turn to end. Two differences: W ties
ultracode to models with effort `xhigh` and lifts the limit of subagents at once; here it works with every model, and the limit stays.
A repository can switch both off, not on: that would spend the person's money.

## Leaving

Nobody may pay for work that nobody sees. A run ends when a terminal leaves its conversation (`/exit`, `/clear`, `/resume`, `/stop`) and
no other shows it within 5 seconds, and 60 seconds after the last terminal is gone without a word. A conversation in the background
(`/background`) keeps its runs, and one of an API client that has no terminal does too: that client has to stop them. The end is noted in the
conversation, without a turn. The daemon does not exit for being idle while a run goes on.

## Which goja

goja has no releases. `d06156346660` is on its default branch, of 2026-12-12: the version that
[GHSA-99v7-w4pm-qq65](https://github.com/dop251/goja/security/advisories/GHSA-99v7-w4pm-qq65) (32-bit programs only) names as fixed. It
also has the fix of [GHSA-943p-h5rg-xv8p](https://github.com/dop251/goja/security/advisories/GHSA-943p-h5rg-xv8p), with which a script could
write anywhere in memory. Older ones stay listed as vulnerable; nothing newer (looked at on 2026-12-25) is needed here.

## What it costs

Measured on 2026-12-25, linux/amd64, Go 1.26.12, on e5e896df (19,509,410 B):

| | Added |
| --- | ---: |
| goja as it is, with regexp2, sourcemap, pprof and x/text | 9,990,144 B |
| the same with nothing inlined in them (used; now 28,962,978 B in all) | 9,125,888 B |
| a trial copy without reflect's `Method` | 6,828,032 B |
| and without x/text's tables for sorting by language | 5,480,448 B |
| a program of its own, packed with gzip | 3.5 MB |

goja asks reflect for methods by number, and then the linker keeps every exported method of the whole program. Only a changed copy of
goja could avoid that; the owner of the code would have to decide on one.

**In reserve, not used** (decided on 2026-12-25): one file of goja, `object_goreflect.go`, changed at build time with Go's `-overlay`,
so that `buildMethodsInfo` finds no methods and `_getMethod` returns nothing. 2,297,856 B less in the table above. A copy with `replace`
in `go.mod` would break `go install …@version`. Scripts get no Go object from us, so none would miss a method. It is not used because the
engine runs what a model wrote and should be exactly the published one, and because `go install` and the release should give the same
program. First come the savings in PRD-036, "What takes the room".

Each start of `onlybash` takes 5.6 million instructions (about 1 ms) and 3.8 MB more, because goja's packages prepare tables. Only the
engine as a program of its own would avoid that.
