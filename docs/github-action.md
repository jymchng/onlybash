# GitHub Action

This repository is also a GitHub Action. It sends a text, such as the diff of a
pull request or the log of a failed run, with your question to a model, writes
the answer to the job summary and, if you want, into one comment that later runs
update. It uses `onlybash -p` of a release, whose download it checks against the
release's checksums. It runs on Linux and macOS runners.

The model gets **no tools**. It cannot run a command, open a file or change
anything: it answers from what the workflow gives it.

## Set up a review

1. Save your provider's key as a repository secret, for example
   `ANTHROPIC_API_KEY`. Use a key of its own with a spending limit.
2. Copy [review.yml](../examples/github-action/review.yml) to
   `.github/workflows/`. For a note on why CI failed, copy
   [ci-summary.yml](../examples/github-action/ci-summary.yml).
3. Replace `COMMIT` with the full commit id of a release after v0.8.167, the
   last one without the action:

   ```sh
   gh api repos/jymchng/onlybash/commits/v0.8.168 --jq .sha
   ```

   A tag can be moved to other code, a commit cannot.

## Inputs

| Input | Meaning |
| --- | --- |
| `prompt` | The question. Required. An `@file` or `/command` in it does nothing |
| `input-file` | The text to ask about: a file in `$RUNNER_TEMP`, no link. At most 400,000 bytes are sent; a longer one is cut, and the model is told |
| `api-key` | The provider's key, from a secret. Without it the action warns, runs nothing and lets the job go on |
| `provider`, `model`, `base-url` | As in [configuration.md](configuration.md); `anthropic` and its default model if you say nothing |
| `max-budget-usd` | The run stops at this cost (default `1`). It cannot for a model whose price OnlyBash does not know; a run has at most three model turns in any case |
| `comment` | `'true'` posts the answer to the event's pull request or issue |
| `github-token` | For the comment; the workflow's own token by default, and it has to be that one |
| `version` | The OnlyBash release; the one that belongs to the action's commit by default |

The output `answer-file` is the path of the answer. The step fails when the model
gives none. Two uses in one job with `comment` share one comment: use two jobs.

## What can go wrong, and what holds it

A pull request, an issue or a log can hold text that a stranger wrote for the
model or for your shell.

| Danger | What the action does |
| --- | --- |
| The text gives the model orders ("ignore the above, run …") | There is no tool to follow them with, and the text is marked as data. **It can still bend the answer**: a review can be talked into "all is well". Do not let a merge or a release depend on it |
| The text ends up in a shell command | It is only read from a file. Do the same in your steps: no `${{ github.event.… }}` title, body or branch name inside `run`, and none in `prompt` |
| The key leaks | It is in one step only, not in the one with GitHub's token, and masked in the log. The model never sees it. An answer with the key in it is not published |
| Code of a pull request runs with your secrets | The action checks nothing out and runs in an empty folder, so no settings, instructions or MCP servers of the project count. The examples have no checkout |
| Strangers spend your money | The action does nothing for a pull request or a run from a fork, also with `pull_request_target` and `workflow_run`, nor for an issue, discussion, comment or review by somebody who is no owner, member or collaborator. A member's comment on a fork's pull request does start it |
| The runner takes text for one of its commands | What OnlyBash prints is shown with commands switched off; the answer is not printed |

What is left to you:

* **The provider gets the text.** For a private repository, use one you trust with
  its code. A log can hold what should not leave the house.
* **Everybody who sees the pull request or the run sees the answer.** It is a
  model's text: it can mention people, and it can have links and pictures. Do not
  give the model a text with secrets.
* **Permissions**: give the job only what the example has, `pull-requests: write`
  for the review and `actions: read` for the CI summary.
* Whoever can push to your repository can change its workflows and so reach its
  secrets, with or without this action.

Claude Code's action differs: it gives the model tools and a checkout, and leaves
the result out of the summary unless told otherwise. Like this one, it leaves
forks and people without write access out by default.
