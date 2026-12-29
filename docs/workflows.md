# Workflows

A workflow is a JavaScript file that starts many subagents and combines their answers. Workflows made for Claude Code run here as they
are. It works beside the conversation: you can go on typing, and its result arrives as a task notification.

## Starting one

- **A saved one:** type `/` and its name, with its input behind it: `/triage 12, 14 and 20`. Input that is valid JSON reaches the script
  as that value, other text as a string.
- **A new one:** ask for a workflow, or write `ultracode` somewhere in your prompt; the model writes it.
- **`/deep-research QUESTION`** comes with OnlyBash: it searches the web and writes a report with its sources ([below](#deep-research)).

Saved workflows are `.js` files in `.claude/workflows/` or `.onlybash/workflows/`, from the working directory up to the repository's top,
and in `~/.claude/workflows/` or `~/.onlybash/workflows/`. The nearest one of a name counts, and a skill of the same name goes before it.
A [plugin](plugins.md) brings those in its `workflows/` folder, or in what `workflows` in its manifest names: `/PLUGIN:NAME`.

### Deep research

`/deep-research QUESTION`

As in Claude Code only you start it, never the model on its own, and it has one size. Of our own is a smaller one:
`/deep-research small: QUESTION`, or `--size small QUESTION`.

| | Angles | Pages read | Claims | Checks of each | Agents, at most | Model requests, usually | Turns, at most |
|---|---|---|---|---|---|---|---|
| without an option | 5 | 12 | 10 | 3 | 51 | 260 | 276 |
| `small:` | 2 | 3 | 3 | 2 | 15 | 50 | 72 |

You see these numbers before it starts. The usual ones were measured with one model: `small` took 30 to 60 requests and 170,000 to
600,000 tokens in five runs, the other 260 requests and 2.8 million tokens in one. The turns are the hard limit: each agent has its own and answers with what
it has when it gets there, so the run ends with a report, or says why there is none. A turn is a model request. Each long page that an
agent opens costs one more, and so do a request that is sent again after an error and the checks of auto mode.

- Each claim is one fact that a page states, in the words of the agent that read it. Claims from several pages can only be put together,
  not reworded.
- A check opens the pages of a claim. Only pages that state all of it are cited. A claim that a check finds only partly supported is left out.
- The report rests on the claims that hold; a sentence that says more than its claims is removed. What was not confirmed, and what the
  sources do not answer, stands below it.

All of this is work of the model, so it can still be wrong: open the pages where it matters. It needs the web tools;
`"disableBundledSkills": true` takes it away.

### Ultracode

| | |
|---|---|
| `ultracode` in a prompt | asks for a workflow for this one task. The footer says so while you type. `alt+w`, or backspace just after the word, skips it for this prompt; so do backticks around the word. It counts only in what you type, not with `-p` or in a schedule, and not in a large paste. Off for good: `"workflowKeywordTriggerEnabled": false` |
| `/effort ultracode` | the model plans a workflow for every larger task of this session without being asked, which costs far more tokens. The footer shows `ultracode`; `/effort ultracode off` ends it. Auto mode then does not ask before the first one |
| `--effort ultracode` | the same from the start, with effort `xhigh` |
| `"ultracode": true` | the same in every session, at its usual effort. A repository's settings cannot turn it on |
| `"workflowSizeGuideline"` | `small`, `medium` or `large`: the model aims for fewer than 5, 10 or 50 agents. It is advice, no limit |

```js
export const meta = {
  name: 'triage',
  description: 'Reads issues and sorts them',
  phases: [{ title: 'Read' }, { title: 'Sort' }],
}
phase('Read')
const notes = await pipeline(args.split(','), id => agent('Read issue ' + id + ' and say what it needs', { label: id }))
phase('Sort')
return await agent('Sort these by urgency:\n' + notes.filter(Boolean).join('\n'))
```

| In a script | |
|---|---|
| `agent(prompt, options)` | Starts a subagent, which sees only the prompt. It gives its answer, or `null` when it was stopped or its model failed. Options: `label`, `model`, `schema` (a JSON Schema of type `object`; the answer is then an object), `agentType`, `isolation: 'worktree'`, and of our own `maxTurns`: the agent ends after so many model turns, and with a `schema` the last one is for its answer |
| `pipeline(list, fn)`, `parallel([fn, …])` | Many at the same time; what fails becomes `null` |
| `phase(title)`, `log(text)` | Group the agents that follow (those before any `phase` count to the first one in `meta`); tell you something |
| `args` | The input |

There are no files, commands, network or imports in a script, and no clock or random numbers: its agents do that work.

## What you are asked

Before a run you see its name, file, phases, input, how many agents it can start, and the whole script (`pgup` and `pgdown` move in it).

| | Asks |
|---|---|
| manual, acceptEdits, plan | before each run; for one with a name of its own (saved, of a plugin, `/deep-research`) you can say not to ask again in this project |
| auto | before the first run; later the judge decides |
| bypass | never |
| dontAsk, and `-p` in a mode that asks | cannot ask, so it is refused; the rule `Workflow` or `Workflow(name)` in `allow` permits it |
| **a file that came with the repository** | **in every mode, bypass too**, until you say not to ask again. That holds for its content: when the file changes, it asks again. `-p` refuses it until then |

Its agents work in the conversation's permission mode, with its rules; a script cannot loosen them.

## Watching and stopping

`/workflows` lists the runs. Enter opens a run (its phases with their agents), a phase, and an agent: its prompt, its
list if it keeps one, its latest tool calls with their state, and its result. Enter there shows the prompt and the result whole and
each call with what it was given and the start of what came back. The
footer counts what runs. It says `Large workflow` for a run of more than 25 agents (with a `workflowSizeGuideline`, of more than that aims
for), or one that is likely to take more than 1.5 million tokens. That is a hint and stops nothing; with ultracode on it is not shown.

| Key | |
|---|---|
| `x` | stops the run, or the selected agent: the script gets `null` for it |
| `p` | pauses the run: its working agents stop. `p` again goes on, also for a run that failed or was stopped |
| `r` | has the selected running agent start again from its prompt, at most five times. Files that it changed stay changed |
| `f` | shows only the agents of one state, then of the next |
| `s` | saves the run's script as `/NAME`, for the project or for yourself; tab switches. It is not written through symbolic links |

The row at the end says how many agents failed, because their provider did not answer for example: the script got `null` for them.
Going on asks these again.

**Going on** repeats the script with the answers there are: an agent that finished is not asked again and costs nothing. From the first
call that differs on, because you changed the script or an agent answered something else, all agents work again; so does one that failed
or was stopped. You can also ask for it in the conversation, after a restart of OnlyBash too: each run keeps its script and its answers with
the conversation (`script_path`, `run_id`), and the model may start an edited copy.

A run also ends

- when the turn's or the session's limit is reached (`--max-budget-usd`, `defaultSessionBudgetUsd`, tokens, time): all its agents count, also
  those that its agents start;
- when you leave the conversation (`/exit` and `Ctrl+C` or `Ctrl+D` twice ask first): `/exit`, `/clear`, `/stop`, or a closed terminal, about a minute after it is gone. The conversation
  says so when you open it again. `/background` keeps the run going;
- with the daemon. When that is killed, the conversation says so, and the model hears with your next message how to go on
  with the run. `onlybash -p` waits for its workflows, and stopping it (ctrl+c, TERM) stops them. One that is
  killed outright (KILL) leaves them to run to their end; the limits still hold.

## Limits

1,000 agents a run and 16 at once (fewer on a small machine; `ONLYBASH_WORKFLOW_MAX_CONCURRENT_AGENTS`, 1 to 256), 4,096 items in a list, 30
seconds of computing without waiting for an agent, 512 MB. `"disableWorkflows": true` in the settings, or `ONLYBASH_DISABLE_WORKFLOWS=1`,
switches workflows off, and so does **Dynamic workflows** in `/config` (`"enableWorkflows": false`), for you alone.

Not there yet: restarting an agent by itself when it falls silent: the request to its model is repeated instead (so `stallMs` has no
effect). [PRD-081](prds/081-workflow-scripts.md) has the reasons
and what the engine may and may not do.
