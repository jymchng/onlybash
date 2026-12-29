# Programs that run OnlyBash

For editors, CI jobs, bots and scripts that start `onlybash` and read what it
writes. This page lists every output that a program reads, where it is described
in full, and what may change in which version.

## A conversation from a program

Two examples hold a conversation and answer the permission questions in it. They
need nothing but the language, and CI runs them:

* [ask.py](../examples/programs/ask.py), for Python 3.8 and later
* [ask.ts](../examples/programs/ask.ts), for Node.js 22.18 and later

Three rules carry over to any language:

1. Read stdout line by line, and leave out what you do not know: lines of other
   types, and fields.
2. Keep stdin open until you have read a `result` for every message. When it
   closes, open questions are refused.
3. Read stderr too, or send it to a file. It is for people, and its text can
   change in any version.

For one question without a conversation this is enough:

```bash
onlybash -p "Say hello" --output-format json | jq -r 'if .is_error then "failed: " + .result else .result end'
```

## What a program reads and writes

| What | Where it is described | Against Claude Code's public documents |
| --- | --- | --- |
| `-p` text | [Command-line options](reference.md) | the answer alone on stdout; everything else is on stderr |
| `--output-format json` | [What a script reads](reference.md#what-a-script-reads-from--p) | the same names; `total_cost_usd` is `null` when a price is not known; a failed result has `result` as well as `errors`; an API error has the subtype `error_during_execution` where Claude Code has `success` with `is_error`. **`is_error` is right in both**; `api_error_status` is not there |
| `--output-format stream-json` | the same place | `system/init` has `onlybash_version`; what subagents say comes only with `--forward-subagent-text`, their calls always; tools have OnlyBash's names (`bash`, not `Bash`); a `tool_result` has one line about what a call answered, or why it was refused, where Claude Code has the whole answer: `onlybash session export --all ID` has that |
| `--input-format stream-json` | [What a script sends](reference.md#what-a-script-sends-to--p) | text and pictures; `shouldQuery` and `priority` of a message have no effect |
| Questions and interrupts | [Questions to the program](reference.md#questions-to-the-program-and-interrupts) | the names of the Agent SDK; the lines themselves are OnlyBash's own. Only with `--permission-prompts host`; a call runs as it is or not at all, and no answer is kept for later |
| `--permission-prompt-tool` | [Options](reference.md) | `updatedInput` has no effect; the input has `command`, `file_path`, `url` or `detail` only |
| `--json-schema` | [Options](reference.md) | the same `structured_output`; the schema has to be of type `object` |
| `--json` of a command, and `auth status` | below | OnlyBash's own |
| Exit codes | below | the same |
| Hooks: input, output, exit codes | [Hooks](configuration.md#hooks) | the same names, also those of the tools |
| The status line's input | [Status line](tui.md#status-line) | the same names; the fields that are missing are in [parity.md](parity.md) |
| The HTTP API and its events | [api.md](api.md) | OnlyBash's own |
| The GitHub Action | [github-action.md](github-action.md) | another one than Claude Code's |

## Exit codes

| Code | When |
| --- | --- |
| `0` | It worked. With several messages on stdin: every one of them |
| `1` | It failed. With JSON output the last line says why |
| `2` | The command line is wrong. Nothing was started, and only stderr says why |
| `129`, `130`, `143` | Stopped by a closed terminal, Ctrl+C or `SIGTERM`. JSON output still ends with a `result` |
| `141` | Nobody reads the output any more; there is no last line |

`onlybash daemon status` has `1` when no daemon runs. Some mistakes in the command
line have `1`, too: do not tell `1` and `2` apart to find out whether something ran.

## stdout and stderr

With JSON output every line on stdout is one whole JSON value, and the last one is a
`result`, however the run ended. Two cases have none: a wrong command line, and a
program that was killed (`kill -9`) or whose reader has left. Notes, warnings and
progress go to stderr.

A slow reader slows the run down; nothing is dropped. A run that is stopped waits five
seconds for a reader that has stopped reading.

## What may change

OnlyBash has a version `0.8.N`, and every release raises `N`. So the number does not
say whether a script has to change. The [changelog](../CHANGELOG.md) does, under
**What scripts will notice**.

| What | When |
| --- | --- |
| A new field, line type, `subtype`, `terminal_reason`, error word or event; a new value in a list such as `tools` | In any release, without a word there |
| A field that goes, gets another name or another type; another exit code; a line that is no longer written; a default that decides whether a question comes | It stands under **What scripts will notice** in the release that changes it, and where both can be there, the old one stays for at least one release beside the new one |
| The same, to repair a security fault | At once, and it stands there too |
| Texts for people: stderr, `result` of a failure, `message`, `description`, and output without `--json` | In any release. Do not search them for words |

Files in the repository hold the contract, and a test in CI compares them with what the
program writes, so that a change is seen in review:

* [commands.golden](../cmd/onlybash/testdata/contract/commands.golden): the fields of every `--json`
* [program.golden](../cmd/onlybash/testdata/contract/program.golden): a conversation with questions, an interrupt and mistakes
* [print_lines](../internal/tui/testdata/print_lines): the lines of each way a run can end
* [contract.golden](../internal/hooks/testdata/contract.golden): what each hook reads
* [inventory.golden](../internal/server/testdata/inventory.golden): the routes of the API
