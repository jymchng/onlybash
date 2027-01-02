# PRD-070: Trust in a folder's own settings

Status: implemented · Wave: owner request · Depends on: PRD-058 (hook approvals)

The project owner decided this on card #120: ask once per folder; with nobody to ask, ignore the risky
settings and warn. On card #146 the owner decided to follow Claude Code in git checkouts too: ask there as
well, once per repository. What a committed file sets stays limited in a trusted folder (owner, 2026-12-22).

## Problem

`.onlybash/settings.local.json` is the person's own file and applies in full. In a git checkout OnlyBash
checks that: a file git tracks came with the repository and only narrows (`internal/config/committed.go`).
Outside git nothing was checked. A folder unpacked from an archive could name an `apiKeyHelper`, an MCP
server or a `PATH`, and OnlyBash ran it at the start. An archive with a `.git` folder in it passed for a
checkout with a file of the person's, and git, which OnlyBash runs there, can start programs that the
repository's configuration names.

## Goal

Nothing in such a file that could do harm takes effect before the person said so, once, having seen it.
Runs without a person go on, without those settings.

## Non-goals

- Wider rights for committed settings after a yes, or a separate answer about instructions, skills or code.
- Following the scripts that settings name, as MCP approvals do.
- Replacing the approval of hooks, plugins or a repository's MCP servers.

## Design

**Git repositories** (card #146). An interactive start, `--bg` and `onlybash trust` ask about the repository
before anything of the folder's is read and before git runs there. The repository is found from its files
(`repositoryOf`): the nearest `.git`, or a folder git would take for a bare repository. The answer is kept
under its root; a worktree counts as its main checkout if that names the worktree back. A nested
repository or a submodule has its own `.git`, so it is asked about on its own. The question lists the
risky keys of `settings.local.json` in the folder and at the top of the checkout. A yes is kept as
`"repository": true`, without a hash: later changes do not ask. A no or no answer starts nothing and is not
kept. After a yes, `committed.go` works as before: git says whose the local file is, and committed files
only narrow. An unreadable store starts nothing.

**The home folder.** A start in it asks each time and the answer ends with the session: for a home kept in
git nothing is written; outside git, where the daemon reads the answer from the store, it is removed when
the client ends. A folder inside a home kept in git is asked about for itself, by the rules for folders
outside git: one yes must not cover everything below the home folder.

**Without a person.** `-p` in a checkout is as before. `--bg` is refused with the command to run when the
folder still needs an answer, in git or not; so is the client in a checkout when its input is no terminal.

**Other folders** are those with no version control above them, and those of which the git repository above
them tracks no file, until that repository is trusted. The person's own OnlyBash folder needs no answer,
unless there is no home folder at all: then `./.onlybash` is the project's. The rest of this section is
about them.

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
invisible characters written out and secrets hidden. It needs a terminal on stdin.
Everything else but `--bg` (`-p`, `--json`, pipes) gets the warning, and the daemon logs one for each turn in
such a folder.

**Imports from outside** (card #278). Instruction files can load others with `@path`. For a project's file
that leads outside the start folder, links resolved, there is a second question after this one, once per
project, kept as `outside_imports` under the same folder as the trust in a repository. A yes covers later
imports too, as in Claude Code. A no or no answer leaves them out and the session starts. Deny rules, the
sandbox's hidden files and OnlyBash's own files hold whatever the answer
([configuration.md](../configuration.md#importing-files)).

**`onlybash trust [FOLDER]`** shows the same and asks. Without a terminal it needs `--hash`, as
`onlybash hooks approve` does. `--revoke` forgets the answer.

**OnlyBash's own writes.** Before it writes the file for the person, it checks what is there. If that was
trusted or harmless, the new content is trusted. If not, a risky change is refused with the command to
run: the write must not vouch for settings nobody looked at.

**The agent** cannot grant trust in the modes that ask or refuse: commands and edits that name the store,
`onlybash trust`, and the commands that write the local file (`config set --local`, `mcp add`) count as
changes to the person's approvals (`touchesApprovals`). As there, this is a heuristic, bypass mode never
asks, and the limit on what a command can reach is the sandbox.

## Differences from Claude Code

Compared with its pages on permissions and security, read on 2026-12-23
([notes](../../research/claude-code-settings/workspace-trust.md)).

| Claude Code | OnlyBash | Reason |
|---|---|---|
| After a yes, committed `permissions.allow`, `additionalDirectories`, `env`, helper commands and marketplaces apply | They stay ignored, with a warning | Owner's decision of 2026-12-22: a later pull must not widen what the agent may do |
| Hooks and project MCP servers need no approval of their content in a trusted folder or with `-p` | They keep their approval, trusted or not | PRD-058 and the MCP approvals are stricter, and are kept |
| Outside git the question comes in every folder | Only when `settings.local.json` sets something risky | Card #120: git is not asked there, and nothing else would change with the answer |
| Outside git a yes covers later changes and subfolders | It covers exactly the settings shown, in that folder | Card #120: an archive can be unpacked over a trusted folder |
| Outside git a no ends the start | It goes on without the risky settings | Card #120 |
| `-p` counts as trusted everywhere | In git the untracked local file counts; outside git its risky settings do not | Card #120 |
| A trusted parent folder extends to folders below it | Only inside one repository | Follows from the row on subfolders |
| The home folder is asked about in every session | Outside git only when its file is not the person's own OnlyBash folder and sets something risky | As for other folders outside git |
| A folder in a home kept in git has the home folder's repository as its key | It is asked about for itself | One yes would cover everything below the home folder |
| `/cd` and `--add-dir` ask about the folder they name | `--add-dir` does not ask | OnlyBash reads no settings from an added folder, and has no `/cd` |
| A local file in a symlinked `.claude` waits for trust | It counts as committed, after a yes too | Git cannot say whose the target is |
| The question can be answered by editing `~/.claude.json` | `onlybash trust`, with `--hash` in scripts | The answer stays bound to what was shown |

## Existing users

In git checkouts they already use, people are asked once per repository, at the next interactive start or
`--bg`. A script that uses `--bg` in a repository stops with the command to run until someone has. `-p` and
the settings themselves do not change.


A hand-written `settings.local.json` outside git stops counting until its owner answers. They are asked at
the next start, or the warning gives the exact command. Taking existing files as trusted was rejected:
they cannot be told from unpacked ones.

## Known limits

- `-p` in an unpacked archive that contains a `.git` folder uses its local file, as in Claude Code.
- Trust in a repository is kept by path: another repository put in the same place is trusted too.
- (Solved with card #544: a session opened from the agents hub, `/tasks` or with `attach` whose folder is another one is asked about first.)
- In the home folder outside git, a client that is killed leaves its answer in the store, for exactly those
  settings.
- The scripts that trusted settings name can change without a question.

## Tests

`internal/config/folder_trust_test.go`, `cmd/onlybash/cli_trust_test.go`,
`TestAutoModeRefusesToApproveHooks` (`internal/runtime`).
