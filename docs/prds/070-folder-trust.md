# PRD-070: Trust in a folder's own settings

Status: implemented · Wave: owner request · Depends on: PRD-058 (hook approvals)

The project owner decided this on card #120: ask once per folder; with nobody to ask, ignore the risky
settings and warn.

## Problem

`.onlybash/settings.local.json` is the person's own file and applies in full. In a git checkout OnlyBash
checks that: a file git tracks came with the repository and only narrows (`internal/config/committed.go`).
Outside git nothing was checked. A folder unpacked from an archive could name an `apiKeyHelper`, an MCP
server or a `PATH`, and OnlyBash ran it at the start.

## Goal

Nothing in such a file that could do harm takes effect before the person said so, once, having seen it.
Runs without a person go on, without those settings.

## Non-goals

- Trust in a git checkout, or in a folder's instructions, skills or code.
- Following the scripts that settings name, as MCP approvals do.
- Replacing the approval of hooks, plugins or a repository's MCP servers.

## Design

**Which folders.** Those with no version control above them, and those of which the git repository above
them tracks no file. The second kind covers a home folder kept in git, where everything unpacked below it
is "untracked". A checkout behaves as before. So does the person's own OnlyBash folder, unless there is no
home folder at all: then `./.onlybash` is the project's.

**Which settings.** What a committed file may not set (`narrowed`, an allow-list, so a new setting is
risky until someone decides otherwise), plus `mcpServers`, `availableModels`, a `mode` other than
`guided`, and skills switched on. Left out: hooks and plugins, which have approvals of their own, and keys
that count in no project file. A file with none of these is used in full without a question.

**The answer** is in `~/.onlybash/folder-trust.json` (0600, locked, replaced atomically): the folder with
links resolved, and a SHA-256 over the risky settings as OnlyBash read them. The hash is compared with
the settings being loaded, so there is no gap between check and use. Up to 20 trusted versions are kept
per folder. A no is kept for exactly the refused version and removes earlier ones. An unreadable store or
an unknown version trusts nothing, and the warning says so.

**Asking.** The question comes before the terminal client opens, not in it: `env`, `apiKeyHelper` and the
permission mode are read while it starts. It lists every risky key with its value in full, control and
invisible characters written out and secrets hidden. It needs a terminal on stdin, stdout and stderr.
Everything else (`-p`, `--bg`, `--json`, pipes) gets the warning, and the daemon logs one for each turn in
such a folder.

**`onlybash trust [FOLDER]`** shows the same and asks. Without a terminal it needs `--hash`, as
`onlybash hooks approve` does. `--revoke` forgets the answer.

**OnlyBash's own writes.** Before it writes the file for the person, it checks what is there. If that was
trusted or harmless, the new content is trusted. If not, a risky change is refused with the command to
run: the write must not vouch for settings nobody looked at.

**The agent** cannot grant trust in the modes that ask or refuse: commands and edits that name the store,
`onlybash trust`, and the commands that write the local file (`config set --local`, `mcp add`) count as
changes to the person's approvals (`touchesApprovals`). As there, this is a heuristic, bypass mode never
asks, and the limit on what a command can reach is the sandbox.

## Existing users

A hand-written `settings.local.json` outside git stops counting until its owner answers. They are asked at
the next start, or the warning gives the exact command. Taking existing files as trusted was rejected:
they cannot be told from unpacked ones.

## Known limits

- An archive that contains a `.git` folder looks like a checkout with an untracked file of the person's.
- The scripts that trusted settings name can change without a question.

## Tests

`internal/config/folder_trust_test.go`, `cmd/onlybash/cli_trust_test.go`,
`TestAutoModeRefusesToApproveHooks` (`internal/runtime`).
