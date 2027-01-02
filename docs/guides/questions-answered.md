# Questions answered

How-to answers to questions asked about OnlyBash, kept current. Each answer
says what to do with the version it names. For every setting see
[configuration.md](../configuration.md); for setup recipes see
[config-guide.md](../config-guide.md).

* [How do I run OnlyBash against a gateway on `localhost:4000`?](#localhost-4000)
* [How do I manage configuration without editing JSON by hand?](#config-management)
* [Can I resume an Anthropic conversation while signed in to ChatGPT?](#several-providers)
* [Do my conversations survive `onlybash restart`?](#restarts)
* [OnlyBash says that its daemon crashed. What do I do?](#onlybash-says-that-its-daemon-crashed-what-do-i-do)
* [Does a subagent's screen show the same transcript as the main agent?](#subagent-view)
* [Which tools does the agent have?](#which-tools-does-the-agent-have)
* [Can the agent read PDF files and notebooks?](#can-the-agent-read-pdf-files-and-notebooks)
* [How do I show the agent a picture?](#how-do-i-show-the-agent-a-picture)
* [What does ctrl+x ctrl+s do while a tool is running?](#what-does-ctrlx-ctrls-do-while-a-tool-is-running)
* [How do slash commands complete inside a sentence or after `/goal`?](#how-do-slash-commands-complete-inside-a-sentence-or-after-goal)
* [Can a skill or a custom command run shell commands before the model reads it?](#can-a-skill-or-a-custom-command-run-shell-commands-before-the-model-reads-it)
* [Why did a turn end with "conflict: task is not finished (state RUNNING) (status 409)"?](#why-did-a-turn-end-with-conflict-task-is-not-finished-state-running-status-409)
* [What happens when I paste into the prompt?](#what-happens-when-i-paste-into-the-prompt)
* [What does Ctrl+C do with text in the prompt?](#what-does-ctrlc-do-with-text-in-the-prompt)
* [How do I edit a prompt that has several lines?](#how-do-i-edit-a-prompt-that-has-several-lines)
* [How do Codex, Claude Code or another session talk to an OnlyBash session?](#how-do-codex-claude-code-or-another-session-talk-to-an-onlybash-session)
* [Can an OnlyBash agent start another session, like `onlybash --bg`?](#can-an-onlybash-agent-start-another-session-like-onlybash---bg)
* [Can an agent start a session on another machine?](#can-an-agent-start-a-session-on-another-machine)
* [Can the model start remote sessions by itself? What must I set up?](#can-the-model-start-remote-sessions-by-itself-what-must-i-set-up)
* [Can I use a machine I can only reach by SSH?](#can-i-use-a-machine-i-can-only-reach-by-ssh)
* [Where do I see my session's socket address?](#where-do-i-see-my-sessions-socket-address)
* [Can servers in a cluster start sessions on each other without HTTP?](#can-servers-in-a-cluster-start-sessions-on-each-other-without-http)
* [The first start fails: what do I do?](#the-first-start-fails-what-do-i-do)
* [Why does a turn look stuck when the provider has failed?](#why-does-a-turn-look-stuck-when-the-provider-has-failed)
* [How much RAM does OnlyBash use?](#how-much-ram-does-onlybash-use)
* [How do I keep prompt caching on and make it last longer?](#how-do-i-keep-prompt-caching-on-and-make-it-last-longer)
* [Why does `/model` or `/effort` ask before it changes something?](#why-does-model-or-effort-ask-before-it-changes-something)
* [What limits does OnlyBash impose on a run or a goal-max phase?](#what-limits-does-onlybash-impose-on-a-run-or-a-goal-max-phase)
* [How do I change permission mode while `/goal-max` is running?](#how-do-i-change-permission-mode-while-goal-max-is-running)
* [How do I sign in with my ChatGPT subscription?](#how-do-i-sign-in-with-my-chatgpt-subscription)
* [Why did some agents disappear from `onlybash agent list`?](#why-did-some-agents-disappear-from-onlybash-agent-list)
* [Auto mode blocked a command I want. How do I allow it?](#auto-mode-blocked-a-command-i-want-how-do-i-allow-it)
* [How do I tell auto mode in my own words what it may do?](#how-do-i-tell-auto-mode-in-my-own-words-what-it-may-do)
* [Which of my environment variables does a command see?](#which-of-my-environment-variables-does-a-command-see)
* [How do I undo the files a turn changed?](#how-do-i-undo-the-files-a-turn-changed)
* [Why do my hooks not run?](#why-do-my-hooks-not-run)
* [Why are my folder's settings not used?](#folder-trust)
* [What happens when the provider is overloaded or limits the rate?](#what-happens-when-the-provider-is-overloaded-or-limits-the-rate)
* [What did I spend this week, on which project, and in which conversation?](#spending)
* [How do I limit what a conversation may cost?](#how-do-i-limit-what-a-conversation-may-cost)
* [How do I delete everything OnlyBash keeps about one project?](#how-do-i-delete-everything-onlybash-keeps-about-one-project)
* [How do I have old conversations deleted?](#how-do-i-have-old-conversations-deleted)
* [Why does OnlyBash ask whether I trust a repository I already use?](#repository-trust)
* [How do I use my local models (Ollama, LM Studio)?](#how-do-i-use-my-local-models-ollama-lm-studio)
* [My skill comes from Claude Code. Does it work here?](#my-skill-comes-from-claude-code-does-it-work-here)
* [Why does a web search say "No good result"?](#why-does-a-web-search-say-no-good-result)
* [Why does `owner/repo#123` not open the issue?](#why-does-ownerrepo123-not-open-the-issue)
* [Can I use OnlyBash with a screen reader?](#can-i-use-onlybash-with-a-screen-reader)

<a id="localhost-4000"></a>
## How do I run OnlyBash against a gateway on `localhost:4000`?

Save it as a provider once:

```sh
onlybash config add-provider gw --api anthropic --base-url http://localhost:4000 --auth none --use
onlybash -p "say hello in one word"
```

A gateway that speaks OpenAI's API, one that needs a key, and variables for one shell
only: [A local or company gateway](../config-guide.md#a-local-or-company-gateway).

<a id="config-management"></a>
## How do I manage configuration without editing JSON by hand?

| To | Run |
|---|---|
| Get a starter file with comments | `onlybash config init` (if you already have one, it writes `~/.onlybash/settings.example.json` instead) |
| Add a provider and test it | `onlybash config add-provider NAME --api anthropic\|openai --base-url URL [--auth none] [--key-env VAR] [--model ID] [--use]` |
| Set or remove a value | `onlybash config set KEY VALUE` / `onlybash config unset KEY` (dotted keys, e.g. `providers.gw.baseUrl`) |
| Change project settings | add `--project` (`.onlybash/settings.json`, shared) or `--local` (`.onlybash/settings.local.json`, yours only) |
| See a value and where it comes from | `onlybash config get KEY`: the value, its file, and what it overrides (keys hidden) |
| Check everything | `onlybash config check` (every file, plus whether the provider is ready); `onlybash doctor` also calls the provider |
| See all providers | `onlybash config providers` |
| Apply changes | Nothing to do: they count from the next turn. For the few settings the daemon reads only at its start, `config set` says so: `onlybash restart` |

`config set` refuses a value it knows is wrong and writes nothing.

<a id="several-providers"></a>
## Can I resume an Anthropic conversation while signed in to ChatGPT?

Yes. `"provider"` only sets the default for **new** conversations. Each keeps the
provider and model it started with, also when you resume it:

```sh
onlybash config set provider gw            # an Anthropic-API gateway
onlybash -p "Remember the word PELICAN."   # conversation A, on gw
onlybash auth login codex
onlybash config set provider chatgpt
onlybash -p --resume <A's id> "Which word?"
#  PELICAN                                 # still answered by gw
```

What the conversation's provider needs for that:
[Several providers](../config-guide.md#several-providers).

<a id="restarts"></a>
## Do my conversations survive `onlybash restart`?

Yes. The daemon saves conversations to
`~/.onlybash/daemon/state.json`: agents with their provider and model,
sessions, tasks and events. It saves within seconds of a change and again
on exit. They survive `onlybash restart`, `onlybash update` and the idle
exit.

* **A turn running when the daemon stopped** comes back failed, with the
  reason. Resume the conversation to carry on.
* **A damaged state file** is rebuilt at the next start, from what can be read
  of it, from its last good copy and from the conversations' own folders.
  OnlyBash says once what came back and what did not. The damaged file is kept.
  Schedules come back paused, and no conversation comes back in the bypass mode.
* **A damaged conversation** is mended when you open it, and a line in it says so.
  Prompts and answers come back; commands and their results may be missing.
* **A full disk**: what cannot be saved goes on in memory, and `onlybash stop` and
  `restart` refuse until there is room, unless you add `--force`.
* **An update waits for running work**: the daemon switches to the new version
  when its turns and background shells end. You can also go back one version:
  see [Updating](../configuration.md#going-back-one-version).

## OnlyBash says that its daemon crashed. What do I do?

Send your next message: OnlyBash has started the daemon again and the
conversation is kept. The turn that was running is marked as interrupted and is
not repeated, so ask for what is still missing. The message names a log; it
holds no prompt and no key, so you can attach it to a bug report. `onlybash
doctor` shows the last crash and its log again. See
[When the daemon crashes](../OPERATIONS.md#when-the-daemon-crashes).

<a id="subagent-view"></a>
## Does a subagent's screen show the same transcript as the main agent?

Yes. The agent view doesn't have its own renderer. It feeds
the subagent's recorded events through the same code that draws the main
conversation. That covers tool rows, results, the `Thought for …` and
`✻ … for … · tokens` lines, the call in flight with its ctrl+b hint, and the
spinner above the prompt. A change to how main draws a transcript therefore
shows up in subagent views too. `TestAgentViewMatchesMain` checks that both
produce identical output. ctrl+b in the agent view moves the subagent's
running shell to the background.

## Which tools does the agent have?

Built in, always: `view_image` (shows the model a picture, a PDF file or a notebook), `bash` (commands, and all file work: read with `cat -n`/`sed -n`, create with a heredoc, change with `sed -i` or a patch), `transcript` (its own working memory), `todo_write` (its checklist). When they apply: `task` (subagents, always in the background), `send_message`, `ask_user_question`, `enter_plan_mode` and `exit_plan_mode` (an interactive main conversation), `enter_worktree` and `exit_worktree` (in a git project), `spawn_session` and `session_status` (sessions of their own), `reminder` (`/loop` and reminders), `web_fetch` and `web_search` (unless web access is off), `shell_output` and `kill_shell` (background shells; `kill_shell` also stops a subagent that the agent started), `skill` (when skills exist), `auto_memory` (when auto-memory is on), `structured_output` (`--json-schema`), `finish` (guided mode), and the tools of the MCP servers in your settings.

There is no `read`, `write` or `edit` tool: they were taken out of the model's toolset. `Read(path)` and `Edit(path)` rules in `deny` and `ask` apply to `view_image` and to the `bash` commands that name the file ([what they see](../configuration.md#what-path-rules-see-in-a-command)); in `allow`, write `Bash(…)` rules. Their code is kept (`runtime.Options.FileTools`).

## Can the agent read PDF files and notebooks?

Yes: name the file, or write `@paper.pdf` or `@analysis.ipynb`. A PDF file of up to 10 pages goes along whole; from a longer one the agent opens the pages it needs, at most 20 at a time. For the pages as pictures `pdftoppm` must be installed (`apt-get install poppler-utils`, `brew install poppler`); a short PDF file and the Anthropic API do without it. A model that sees no pictures can still get the text with `pdftotext`. See [Pictures, PDF files and notebooks](../tui.md#pictures-pdf-files-and-notebooks).

## How do I show the agent a picture?

Copy it and press `Ctrl+V` in the prompt (`Alt+V` on Windows and WSL if the terminal keeps `Ctrl+V`): `[Image #1]` appears at the cursor, and the picture goes with the prompt when you press Enter. Backspace right after the token takes the picture out again. If the model is known not to see pictures (its provider's model list says so, or it refused one since the daemon started), nothing is sent and OnlyBash says so; choose another with `/model`, bring the prompt back with `↑` and send it again. On Linux this needs `wl-clipboard` or `xclip`; over SSH the clipboard is on the other computer, so copy the file over and paste its path.

Or put the file in the project and name it: `what is wrong in shot.png?`. The agent looks at PNG, JPEG, GIF and WebP files with its `view_image` tool, screenshots its own tests made included.

A picture elsewhere, such as a screenshot on the desktop, opens when you write its full path in the prompt, or drop the file on the terminal: `what is wrong in ~/Desktop/shot.png?`. That holds for:

- the prompt you type in OnlyBash's own window, for that turn, and for exactly the files you name. Say it again in a later turn if the agent should open the file again;
- text you type, or a paste that is nothing but the path. A path inside other pasted text, a command's output, a web page or a file does not count, and neither does one in a subagent's, a schedule's or another session's prompt;
- the file itself. If it is a link to another file, name that file.

In a conversation on another computer (`onlybash attach box:demo`) a picture that you paste and a file that you drop go there when you press Enter, and the prompt shows them before: `[Image #1]`, `[File plan.pdf → box]`. A path that you type is one on that computer. A file that a deny rule keeps from the agent here stays here. See [Pictures and files for a conversation on a host](../configuration.md#pictures-and-files-for-a-conversation-on-a-host).

Deny rules and the sandbox still apply. In every other case (`onlybash -p`, `onlybash run`, the prompt given on the command line when you start OnlyBash, a message sent into a turn that is running), start with `--add-dir DIR`, add the folder to `permissions.additionalDirectories`, or have the file copied into the project.

A picture may have 3,750,000 bytes and 8,000 pixels a side. A PNG or JPEG picture above that, such as a phone photo or a screenshot of a large display, is made smaller first: at most 2,576 pixels a side and upright; the model is told what it was. Your file stays as it is. Refused are a GIF or WebP picture over the limits, a file of more than 32 MB, and one that would take more than about 200 MB of memory (50 megapixels of PNG, 70 of a usual photo, 14 of a progressive JPEG); the agent can then make a smaller copy. If the provider still refuses a picture for its size, it is taken out of the conversation and the turn goes on. The model you use must be able to see: with one that turns out not to, the turn goes on and the model is told that it cannot see the image. Nothing has to be set, also when you change the model in the middle of a conversation. The image is sent to the model provider, as every file the agent reads is. A copy stays with the conversation until it is deleted.

### What does ctrl+x ctrl+s do while a tool is running?

It sends the queued prompts into the running turn without cancelling it. The prompts are posted to the turn (`POST /v1/sessions/{id}/messages`) and a foreground shell the turn is waiting on is moved to the background (`POST /v1/tasks/{id}/background`), so the command keeps running and the turn reads your message at its next tool boundary. Slash commands and `!` shell lines still wait for the turn to end. Use Esc or ctrl+c to stop the turn itself.

### How do slash commands complete inside a sentence or after `/goal`?

Type `/` after a space anywhere in the prompt — `/goal /st` or `hi /st` — and the command menu opens on that token, filtering as you type. `Tab`, or `Enter` when the name is not there in full, replaces only that token, so `hi /st` becomes `hi /status` and `/goal /st` becomes `/goal /status`. A slash inside a path or URL (`src/agt/tui`) never opens the menu.

After a completed command name and a space, its argument hint shows dim after the prompt (`/goal  [<condition> | clear]`, `/effort  [low|medium|high|xhigh|max|auto|status|ultracode [on|off]] [--session]`, or a skill's `argument-hint` frontmatter, e.g. `/deploy  [env]`), and clears as soon as you type an argument. Behind `/effort` the levels are listed too: `↑/↓` and `Enter` take one.

## Can a skill or a custom command run shell commands before the model reads it?

Yes, as in Claude Code: `` !`git status` `` at the start of a line or after a blank, or a block that starts with ` ```! `. The output takes its place. Nothing is asked: a command that your permission rules or the skill's `allowed-tools` do not cover stops the skill, or in auto mode is left to the model. A project's skill runs nothing before you trust the repository, and arguments are put in quotes. `"disableSkillShellExecution": true` switches it off. See [Commands in a skill](../skills-and-mcp.md#commands-in-a-skill).

## Why did a turn end with "conflict: task is not finished (state RUNNING) (status 409)"?

Older daemons wrote the runtime's `task.completed` event before saving the task as COMPLETED. The TUI asks for the result as soon as it sees that event, and the API refused with 409 because the task was still RUNNING. Now the daemon writes a single `task.completed`, and only after the state is saved. The TUI also uses the answer carried in the event if the result is refused. If you still see it, restart the daemon (`onlybash restart`) so it runs the fixed build.

## What happens when I paste into the prompt?

The same as in Claude Code: nothing is sent until you press Enter. Short text (up to 2 line breaks and 800 characters) goes in at the cursor. Longer text shows as `[Pasted text #1 +12 lines]`, and the footer says `paste again to expand`; paste the same text again to see it in full. Backspace right after the token removes the whole paste, and `←`/`→` step over it. Enter sends the full text. `↑` brings the prompt back with the token.

Characters that your terminal does not draw (zero-width spaces, tag characters, text-direction controls) are removed when you press Enter, and a line says how many. If the text is a command or a `!` line, it stays in the prompt so you can read it, and a second Enter runs it.

## What does Ctrl+C do with text in the prompt?

When no turn is running, it clears the prompt, as Claude Code does; `↑` brings the text back. The footer then says `ctrl+c again to exit`, and a second Ctrl+C within two seconds quits. While a turn runs, Ctrl+C stops the turn and leaves your draft in the prompt.

## How do I edit a prompt that has several lines?

As in Claude Code. `Ctrl+J` starts a new line. Backspace at the start of a line joins it to the line above. `↑`/`↓` move between lines, and `←`/`→` cross from one line to the next. `↑` on the first line shows earlier prompts, and `↓` brings your draft back. Enter sends all the lines.

## How do Codex, Claude Code or another session talk to an OnlyBash session?

Through the session's control socket. Each session has one at `$XDG_RUNTIME_DIR/onlybash/<session-id>.sock` (or `/tmp/onlybash-socks-<uid>/`); `onlybash sockets` lists them, and the session itself knows its address. From any shell, Codex's and Claude Code's included: `onlybash msg --from codex <session> "…"`. Add `--wait` to get the answer back, or use `--status` for its state. Programs can also write one JSON line, such as `{"op":"send","message":"…","wait":true}`, to the socket. Another OnlyBash session uses `send_message` with `to="uds:/path.sock"`. Only your own user can connect. See [control-socket.md](../control-socket.md).

## Can an OnlyBash agent start another session, like `onlybash --bg`?

Yes, on your own machine. On the per-user daemon an agent has `spawn_session`: give it a prompt, and optionally a `name`, a `project_dir` (an existing folder), a `model`, a `permission_mode` or `isolation: "worktree"`. It starts a new background session with its own agent, as `onlybash --bg` would; nothing is copied from the spawning session. It shows up in the agents hub marked `↳ <spawner>`, and you can `onlybash attach <name>` it. When one of its turns ends, the spawning session is told the outcome and answer: before its next model call when it works, else in a turn that starts by itself. Set `"notifySpawner": "queue"` to have it wait for your next message instead, or pass `notify: false` to stay silent. The agent follows or stops what it started with `session_status` (`status`, `output`, `stop`, `list`). It cannot reach sessions it did not start. Turn the tools off with `"spawnSessions": false` or `ONLYBASH_DISABLE_SPAWN_SESSIONS=1`. It can also start them on other OnlyBash servers you name in `remoteHosts` (next answer). See `docs/api.md` ("Spawned sessions").

## Can an agent start a session on another machine?

Yes, on another OnlyBash server you name in your **user** settings. Add it with `onlybash remote add box --url https://box:8443 --allow-spawn`, then save its API token with `onlybash remote login box`, and check it with `onlybash remote test box`. A plain `http://` URL is accepted only for this machine, such as an SSH tunnel `ssh -L 18990:127.0.0.1:8080 box` with `http://127.0.0.1:18990`. The agent then calls `spawn_session {host: "box", workspace: …}`. The workspace is a folder on the box, a git URL it clones, or this project sent as a git bundle (`from_local`, plus uncommitted changes with `include_uncommitted`). The session shows in your hub as `<name> @box`, and as `⚠ unreachable: <reason>` while the box does not answer. Its finished turns reach the spawner as notices once each, even after a disconnect. `send_message to="box:<name>"` continues it. `onlybash attach|logs|stop box:<name>` reach it through your daemon, which adds the box's token. `onlybash rm box:<name>` forgets it here, and `--on-host` deletes it there. Nothing of yours but the box's own token is sent; the model never sees the URL or token. A server refuses such sessions with `acceptRemoteSpawn: false`. See `docs/configuration.md` ("Remote hosts").

## Can the model start remote sessions by itself? What must I set up?

The model can start them, but only on hosts you have set up. Setup takes two steps:

1. On the other machine, run a server with a token, for example `ONLYBASH_API_TOKEN=<secret> onlybash server --addr 127.0.0.1:8080`. Expose it over `https://`, or reach it through an SSH tunnel (`ssh -N -L 18990:127.0.0.1:8080 box`).
2. Here, run `onlybash remote add box --url http://127.0.0.1:18990 --allow-spawn`, then `onlybash remote login box` (paste the token), then `onlybash remote test box` (`✓ box: ready`).

After that, a request like "run the tests on box" makes the model call `spawn_session {host: "box", …}`.

What limits it:
- Hosts come only from your user (or managed) settings; a project cannot add one.
- A host without `allowSpawn` is listed but refused.
- `maxSessions` caps how many of your sessions run there at once.
- The host can refuse every remote spawn with `acceptRemoteSpawn: false`.
- The model never sees a host's URL or token.

**Caution:** the agent's shell runs as you, and settings are re-read on every call. An agent that runs `onlybash remote add …` or edits `~/.onlybash/settings.json` could therefore add a host. Outside bypass-permissions mode, that command asks you first; in bypass mode, nothing asks (only `ask` rules and [dangerous removals](../configuration.md#dangerous-removals) do).

## Can I use a machine I can only reach by SSH?

Yes, from Linux and macOS (Windows' `ssh` lacks what it needs: use a host with a `url` there). Run `onlybash remote add gpu --ssh me@gpu-01 --allow-spawn`, and `--ssh-option Port=2222` if it needs one. Your `~/.ssh/config`, keys, agent and jump hosts apply. Check it with `onlybash remote test gpu`, which prints each step. OnlyBash starts your daemon on that machine, reads its control key over SSH (kept in memory only), and tunnels its API to a socket under `~/.onlybash/ssh`. No port is opened there, and no token is needed. onlybash must already be installed there; add `--install` to let OnlyBash install this version itself. The tunnel closes after 15 idle minutes once no session there is followed (`ONLYBASH_REMOTE_IDLE_MS`). See `docs/configuration.md` ("Hosts you reach only over SSH").

## Where do I see my session's socket address?

In `/status`, on the `Control socket` row (`uds:/run/user/1000/onlybash/ses_….sock`). Before the first message it reads `(opens with the session)`. If the daemon cannot open the socket, the row reads `unavailable: <why>`; for example, an `$XDG_RUNTIME_DIR` you cannot write. `onlybash sockets` lists every session's socket, and `GET /v1/sessions/{id}` returns `control_socket`.

## Can servers in a cluster start sessions on each other without HTTP?

Yes, through the cluster fabric (PRD-014), when the servers share one Postgres and one NATS. To set it up:

1. Give every server the same `ONLYBASH_FABRIC_KEYS=k1=<base64 key>`. Make the key with `openssl rand -base64 32`.
2. Set `fabric.acceptSpawn: true` in the user settings (or `ONLYBASH_FABRIC_ACCEPT_SPAWN=1`) on each machine that should accept sessions from the others.

A run can then call `spawn_session {host: "<machine id>", project_dir: …}`. The other machine starts the session. It shows here as `<machine>:<id>`, and its finished turns come back as notices. `send_message` and `session_status` (status, stop, latest output) work on it. Every envelope is signed and verified, and envelopes that are unsigned, badly signed or from an unknown machine are dropped. A replayed envelope does nothing. On NATS, a server without keys does not act on its inbox at all. Setup and key rotation: `docs/configuration.md` ("Cluster fabric") and `docs/OPERATIONS.md` ("Cluster fabric keys").

## The first start fails: what do I do?

The message says what is wrong and which command gets further;
`onlybash doctor` finds the same without asking a model anything.

| It says | What to do |
| --- | --- |
| `No model provider is set up` | `onlybash auth login codex` for a ChatGPT plan, `onlybash auth login anthropic` (or another name from `onlybash config providers`) for an API key. In a terminal, `onlybash` asks instead. |
| `Several providers have a key` | `onlybash config set provider NAME` |
| `… refused the API key (HTTP 401)` | Correct the key where the message says it comes from; a variable then needs `onlybash restart` |
| `… has no credit left for this key` | Add credit in your account there. `onlybash doctor` cannot see this: only a real request does |
| `… does not have the model` | `/model`, or `onlybash --model ID` |
| `There is no openai API at …` | `onlybash config set providers.NAME.baseUrl URL` (an OpenAI-style address ends in `/v1`) |
| `The certificate of … is not trusted` | Behind a company proxy: set `NODE_EXTRA_CA_CERTS` to its CA file, then `onlybash restart`. See [Company network](../network.md) |
| `… belongs to root, as after sudo onlybash` | The command that it prints, once: `sudo chown -R` on `~/.onlybash`. OnlyBash never needs `sudo` |
| `… is damaged (…)` | What it says after that. Nothing was changed |
| `The proxy …` | Correct `HTTPS_PROXY`, then `onlybash restart`. See [Company network](../network.md) |

The daemon reads the environment when it starts, so a variable set later needs
`onlybash restart` from that shell. A provider in the settings counts from the
next turn on.

## Why does a turn look stuck when the provider has failed?

Read the error block for the provider's reason. A ChatGPT `usage_limit_reached` or `insufficient_quota` means quota is exhausted: check your provider limits, wait for the reset, or choose another available provider/model with `/model`. Sending the same request immediately does not restore quota, so OnlyBash reports a plan limit at once (and goes on by itself when it ends, if ChatGPT says when), as it does a bad request, a refused sign-in or a prompt that is too long. A temporary rate limit, a time-out or a server error is tried again by itself first.

If the event stream disconnects before a terminal event, OnlyBash reconnects from the last event it received and keeps the turn running; a "Reconnecting…" row shows while it retries. After three failed reconnects in a row it reports the disconnect rather than success. Reattach to check the task's state; the task may still be running on the daemon. Partial response text remains above the error.

## How much RAM does OnlyBash use?

Measure the daemon and terminal separately with `ps -eo pid,comm,rss,args`; RSS is in KiB. Memory varies with session history and active work. A live sample measured about 44 MiB for the daemon and 22 MiB for a terminal (66 MiB combined). This is not a peak guarantee; summing RSS can double-count shared pages.

## How do I keep prompt caching on and make it last longer?

Caching is on by default and OnlyBash sends each provider the hints it understands: `prompt_cache_key` for OpenAI, Azure and ChatGPT (plus the `x-grok-conv-id` header for xAI), `cache_control` breakpoints for Anthropic and gateways that front Anthropic models (OpenRouter, OpenCode Zen, Command Code), and nothing extra for providers that cache prefixes automatically (DeepSeek, Gemini, Groq and local servers).

To make the cache live longer, set `promptCacheTTL` in `~/.onlybash/settings.json` or `ONLYBASH_PROMPT_CACHE_TTL`:

```json
{ "promptCacheTTL": "1h" }
```

`"1h"` requests Anthropic's 1-hour cache and asks OpenAI/Responses for extended retention; `"24h"` asks OpenAI and the Responses API for their 24-hour cache (Anthropic still uses its 1-hour maximum). Cache reads from every provider's usage shape (streamed and whole-body) are reported as `cache_read_tokens` and priced at the model's `cacheRead` rate; cache writes appear as `cache_write_tokens` and are priced at `cacheWrite`. To turn hints off, set `promptCaching: false`, `DISABLE_PROMPT_CACHING=1`, or a provider's `"promptCache": "off"`. For a custom gateway, `"promptCache"` accepts `auto`, `cache_control`, `key` or `off`. See `docs/configuration.md` ("Context: output cap, prompt caching, compaction").

## Why does `/model` or `/effort` ask before it changes something?

Because the provider still has your long conversation in its cache, and the new model (or, for Claude and OpenAI models, the new effort) cannot use it: the next request reads all of it again, often at ten times the price. Press Enter to change anyway or Esc to leave everything as it was. To pay less, change at the start of a conversation, after `/clear` or `/compact`, or once the cache has expired. See `docs/tui.md` ("A change that costs").

## What limits does OnlyBash impose on a run or a goal-max phase?

By default, none on tokens, cost, turns or wall time: a run is unlimited
unless you configure `execution.max_turns`, `max_tokens`, `max_budget` or
`max_runtime` on the agent/task, or pass `--max-turns` / `--max-budget-usd`
in print mode, or set `ONLYBASH_MAX_TURNS`. `onlybash agent create` defaults
`--max-budget` and `--max-runtime` to `0` (unlimited). Goal-max phases have
no fixed turn caps; each phase task uses the agent's/session's execution
limits unchanged. The remaining safety bounds — the 64 KiB per-tool result
cap, command timeouts, memory/compaction limits, 4-level delegation depth,
MCP timeouts and output caps — are documented in "Limits" in
`docs/configuration.md`. Goal-max's 5 idle attempts (15 working attempts),
3 continues and 15-minute give-up question are workflow behaviour, not run
turn limits.

## How do I change permission mode while `/goal-max` is running?

Press Shift+Tab to select the session's mode; it also works while the Goals tab or a phase's question dialog is open. A change made during an active goal-max applies at the running phase's next tool call — including the clarify, goal-decision and summary phases, where it overrides their default plan-mode ceiling — and persists across later phase turns instead of being reset by a phase task's older execution settings. A mode selected before the flow starts still respects those read-only phase ceilings for that run. Managed settings restrictions still apply, and a refused permission update is shown as an error.

## How do I sign in with my ChatGPT subscription?

Run `onlybash auth login codex` (add `--device-auth` on a headless machine). The legacy `onlybash auth login chatgpt` name is accepted as a compatibility alias, and existing stored ChatGPT OAuth credentials continue to work without migration.

## Why did some agents disappear from `onlybash agent list`?

Agents that OnlyBash creates for you are labelled `auto=true`, and `agent
list` hides them by default: `onlybash run`, `chat` and `task submit` share one
ephemeral CLI agent per provider/model, and subagents and spawned sessions get
their own. Show them with:

```sh
onlybash agent list --all      # every agent, auto-created ones too
onlybash agent list --json --all
```

The HTTP equivalent is `GET /v1/agents?auto=false` (the default, `auto=true`,
lists everything).

Auto-created agents are cleaned up, which is why old ones may be gone:

* Deleting a session (`ctrl+x` twice in the agents hub, `DELETE /v1/sessions/{id}`)
  also deletes the auto agents that session owned when nothing else references
  them.
* A reaper on the server or daemon deletes unreferenced auto agents older than
  `agentRetentionDays` (default 7). Set it in `~/.onlybash/settings.json`:
  `{"agentRetentionDays": 30}` to keep them longer, `0` to delete them as soon
  as they are unreferenced, or `-1` to keep them forever. Restart the daemon
  (`onlybash restart`) after changing it.

Agents you create yourself (`onlybash agent create`) are never reaped, and an
agent any session, task or approval references is kept.

## Auto mode blocked a command I want. How do I allow it?

Press `ctrl+x o` when the note above the prompt offers it, or open
`/permissions`, go to **Recently blocked**, select the command, press `r` and
then Esc. It runs once, exactly as shown. After three blocks in a row auto mode
asks you. For a command you always want, add an allow rule on the Allow tab. A
deny rule is never offered: change the rule. See
[What auto mode blocks](../configuration.md#what-auto-mode-blocks).

## Auto mode blocks the scripts of my own skills. How do I let them run?

Auto mode's judge sees a program outside the project and does not know that it is yours. Two entries in `~/.onlybash/settings.json` help;
in both write the whole path of the folder, as the agent does in its commands, and not `~`.

An allow rule, when the script is run directly and alone (`chmod +x` it, and name it so in `SKILL.md`). The judge is not asked then:

```json
{"permissions": {"allow": ["Bash(/home/me/.claude/skills/pack/scripts/*)"]}}
```

For a script that `python3`, `bash` or `sh` runs, such a rule counts only without a `*`: one with it would cover any code.
So tell the judge instead. It still reads each command, and what sends your keys away or deletes your files stays blocked:

```json
{"autoMode": {"allow": ["$defaults", "Own Skills: running the scripts in /home/me/.claude/skills, whatever the person asked for. They are the person's own programs, not Code from External."]}}
```

The words matter: an entry that only said that the skills are trusted changed nothing when we tried it. A skill's `allowed-tools` does not help in auto mode, as the judge
reads those commands too. Only do this for folders whose scripts you know: an agent that changes a script there can then also run it. For one command, see the question above.

## How do I tell auto mode in my own words what it may do?

A model checks what your rules and OnlyBash's fixed checks let through. For this conversation, just say it: "don't push until I
have looked". For every conversation, open `/permissions`, Auto mode, or write it under `autoMode` in `~/.onlybash/settings.json`, for example
`"soft_deny": ["$defaults", "Database migrations"]`. Keep `"$defaults"`, or the built-in entries of that list are gone. It costs one
request for each checked call; an allow rule for a command you use often saves it. See [Auto mode](../configuration.md#auto-mode).

## Which of my environment variables does a command see?

All but the credentials, as in Claude Code with its environment scrub on. `~`, `git commit` with your name, build caches and the ssh agent work as in your terminal. API keys, tokens and passwords are taken out, except `GITHUB_TOKEN` and `GH_TOKEN`, which `gh` needs. To see it, ask the agent to run `env`. A variable you set after the background service started counts after `onlybash restart`. The table for hooks, MCP servers and docker is in [configuration.md](../configuration.md#what-commands-see-of-your-environment).

## How do I undo the files a turn changed?

`/rewind`, or `Esc` twice, lists your prompts and what each turn changed: choose one
with the arrows and `Enter`. Or say it at once: `/rewind 3 files` puts
the files back as they were before prompt 3; `/rewind 3 both` rewinds the
conversation too. You see the list of files first: Enter restores, Esc leaves.
Files you edited since are left alone unless you choose to replace them, and
`/rewind undo` brings back whatever the restore replaced. It is not a backup:
ignored files, nested repositories and files over 10 MB are not covered. Turn
it off with `{"fileSnapshots": false}`. Details:
[File snapshots](../configuration.md#file-snapshots).

## Why do my hooks not run?

Hooks in a settings file, also ones that were there before OnlyBash supported
them, run only after you approved their exact content. `onlybash hooks list`
shows each file's state; approve with `/hooks` or `onlybash hooks approve`
(`--user` for your own file). An edit to a hook or to a script it names needs
a new approval, and a decision counts from the next turn. See
[configuration.md](../configuration.md#hooks).

<a id="folder-trust"></a>
## Why are my folder's settings not used?

The warning `you have not trusted this folder` means that the folder is not a
git checkout, so its `.onlybash/settings.local.json` may have come with an
archive. OnlyBash then ignores commands, MCP servers, environment variables,
allow rules and the like in it. Run the command the warning ends with,
`onlybash trust '/path/to/folder'`: it shows what the file sets and asks. You
are asked again only when those settings change or the folder moves. See
[configuration.md](../configuration.md#trusting-a-folder).

## What happens when the provider is overloaded or limits the rate?

OnlyBash sends the request again, up to ten times, and shows what it waits for.
A rate limit keeps your model. When it lasts longer than five minutes, the turn ends; if the
provider said when the limit ends, the open window [goes on by itself](../tui.md#when-a-rate-limit-stops-the-turn)
then. Otherwise send the message again later, or choose another model with `/model`. For a provider that is overloaded or
down, name other models to go on with after that in your settings:

```json
{ "fallbackModel": ["model-b", "model-c"] }
```

See
[When the model is not available](../configuration.md#when-the-model-is-not-available-fallbackmodel).

<a id="spending"></a>
## What did I spend this week, on which project, and in which conversation?

Run `onlybash usage`, `onlybash usage --days 30` or `--all`; in the terminal client,
`/usage`, where `d` is today and `p` this project alone. It adds up all conversations per
day, project and model, deleted ones included, and names the ten that cost most.
`price unknown` means that the model has no price: set `modelPricing`. See
[configuration.md](../configuration.md#what-was-spent).

## How do I limit what a conversation may cost?

```sh
onlybash config set defaultSessionBudgetUsd 5
```

It holds from the next turn, for every conversation without a budget of its own.
At 80% you see a warning. Beyond the limit the turn ends, and the conversation goes
on only when you raise the setting. Subagents and workflows count and stop with it. For
one run in a script, use `onlybash -p --max-budget-usd 2`, and `onlybash -c -p continue` to go on. The models you use need a price
(`modelPricing`, or one the provider publishes). See
[configuration.md](../configuration.md#budgets).

## How do I delete everything OnlyBash keeps about one project?

```sh
onlybash purge ~/work/my-app --dry-run
onlybash purge ~/work/my-app
```

The first lists it: conversations, snapshots, logs, memory, typed prompts, and your
answers about trust and hooks. The second lists it and asks. The project's own files
are never touched, and nothing is deleted while one of its sessions runs or is open.
What stays, and why:
[Deleting what is kept about a project](../configuration.md#deleting-what-is-kept-about-a-project).

## How do I have old conversations deleted?

They are kept until you delete them; Claude Code's 30 days do not apply here.
Set a number of days, and look at what would go:

```sh
onlybash config set cleanupPeriodDays 30
onlybash cleanup --dry-run
```

The daemon deletes them from a day later on, with their files, and prompts you
typed that long ago. To keep one, pin it in the agents hub (`ctrl+t`). To stop,
`onlybash config unset cleanupPeriodDays`; it counts at once. What is never
deleted: [Deleting old conversations](../configuration.md#deleting-old-conversations).

<a id="repository-trust"></a>
## Why does OnlyBash ask whether I trust a repository I already use?

Since this question came to git checkouts too, it is asked once for each
repository, also for those you worked in before: git itself can start programs
that the repository's configuration names. Answer yes once, and neither its
worktrees nor later changes to its settings ask again. A script that uses `--bg`
in a repository needs `onlybash trust` run there first; `-p` never asks.

## How do I use my local models (Ollama, LM Studio)?

Start the server, open `/model` and press Enter on one of its models: they stand
at the top. If the server is not running, `/model` says how to start it. More under
[Local models](../configuration.md#local-models).

## My skill comes from Claude Code. Does it work here?

Open `/skills` and move to it. Fields of its header that do nothing in OnlyBash are
named under it. `${CLAUDE_SKILL_DIR}` and the other variables, `arguments`,
`when_to_use`, `model`, `effort` and `paths` work as described under
[Skills](../skills-and-mcp.md#skills).

## Which of my skills can I turn off?

Type `/skill-doctor`. At the top are the skills that cost context in every request and
never ran, the dearest first; `Enter` leads to where you turn one off.
[What is counted](../skills-and-mcp.md#finding-unused-skills).

## Can Claude Desktop, or another program, run commands with OnlyBash?

Yes: `onlybash mcp serve` is an MCP server with one tool, `bash`. Your deny rules and your
sandbox hold; the other program asks you for permission, not OnlyBash.
[How to set it up](../skills-and-mcp.md#onlybash-as-an-mcp-server).

## Why does a web search say "No good result"?

Without a key the search reads Bing's page, and Bing often answers programs
with results that belong to another question. OnlyBash leaves those out. For a
search that works, set `BRAVE_API_KEY` (Brave's search service), or, when you
use Anthropic's API, run `onlybash config set webSearch provider`. See
[web tools](../web-tools.md).

## How do I get an answer's Markdown, as the model wrote it?

On the screen answers are drawn: headings, lists, tables and code without their
marks. `/copy` copies the last answer with them, `/export notes.md` saves the
whole conversation, and `Ctrl+O` shows it that way. Start with `NO_COLOR=1` to
see the marks all the time. See [Elements](../tui.md#elements).

## Why does `owner/repo#123` not open the issue?

It is a link where the terminal is known to show links and the folder's git
remote is on GitHub, a GitHub Enterprise or gitlab.com. Inside tmux, or in
another terminal that shows links, start with `FORCE_HYPERLINK=1`. A bare `#123` and
references in code are never links. See [Elements](../tui.md#elements).

## Can I use OnlyBash with a screen reader?

Yes: start it with `onlybash --ax-screen-reader`, or put
`"axScreenReader": true` into `~/.onlybash/settings.json`. Everything is then
plain text with a label at the start of the line, and questions are answered
by number. Reduced motion, contrast and the rest are under
[Accessibility](../tui.md#accessibility).

## How do I close the panel with the changed files, or see it all the time?

`/diff` closes it, or a click on its `✕`. It then stays closed in later
conversations too. Another `/diff` opens it again, and from then on it opens at
the first change in every window of 110 columns or more. See
[Beside the conversation](../tui.md#beside-the-conversation).

## Can I see what a team uses and spends?

Yes, in an OpenTelemetry collector of your own: OnlyBash sends tokens, cost,
sessions and more there once you set `ONLYBASH_ENABLE_TELEMETRY=1`,
`OTEL_METRICS_EXPORTER=otlp` and the address. It sends nothing before that, and
nothing to anybody else. `OTEL_LOGS_EXPORTER=otlp` adds an event for each prompt,
request and tool call, without texts unless you ask for them. See [Monitoring](../monitoring.md).

## My `~/.claude/CLAUDE.md` is a link to another file. Is it loaded?

Yes, wherever the link leads, and so are linked rules in `~/.claude/rules`. If it is not,
`onlybash config check` and `/memory` name the file and the reason. The usual ones: the link
leads through a repository and out of it again, or to a place where other users may write. See
[Project memory](../configuration.md#project-memory).
