package runtime

// Tool descriptions, sent with each tool's schema. They follow the contracts
// and usage guidance of Claude Code's tools (when to use a tool, when not to,
// and how), written in OnlyBash's own words. The first sentence of each is
// the summary the system prompt lists, so it must stand on its own.
//
// Descriptions that depend on the run (bash timeouts, web_search's date, the
// skill listing) add their parts where the tool is built.

const bashDescription = `Run a shell command in the workspace and return its exit code, output and duration.
- Each call runs in a fresh /bin/sh -c in the workspace root: a cd or variable does not carry to the next call, so use paths from the root or cd inside the same command. Quote paths that contain spaces.
- It is your only way to work with files. Read them with cat -n, sed -n 'a,bp', head or tail (a large file in parts); create one or replace its content with a quoted heredoc (cat > path <<'EOF' … EOF); change part of one with sed -i, a patch or a short script, then check the result. Search with rg, grep and find. Do not use echo to talk to the user.
- Chain commands that depend on each other with &&, and use ; only when a later command should run even if an earlier one fails. Independent commands can be separate calls in one message.
- Output over the cap is cut: send long output to a file and read it in pieces.
- For servers, watchers and slow builds set run_in_background rather than appending &. You are told when the command ends, so do not sleep or poll.
- Interactive programs (editors, pagers, prompts, git rebase -i) cannot get input: pass flags that keep them non-interactive.
- Git: commit or push only when the user asks, staging named files rather than everything. Do not change git config, skip hooks (--no-verify) or force-push unless the user asks for it.`

const readDescription = `Read a text file from the workspace, returned with line numbers (number, tab, line).
- An image (PNG, JPEG, GIF or WebP) is shown to you as a picture.
- The whole file is returned unless it is very large; then read it in parts with offset and limit.
- Read a file before editing it: edit needs its exact text, without the line-number prefix.
- Read several files at once with several calls in one message.
- It reads files only: list a folder or search contents with bash (ls, rg, grep). Other binary files are refused.`

const writeDescription = `Create a file, or replace an existing file's whole content.
- Writing over a file replaces everything in it: read it (bash) before overwriting, and change only part of a file with bash instead.
- Missing parent folders are created.
- Create files only when the task needs them, and documentation files only when the user asks.`

const editDescription = `Replace exact text in a file and save it.
- old_string must match the file exactly, indentation included, and occur exactly once. If it occurs more than once, include more of the surrounding lines, or set replace_all to change every occurrence (useful for renaming).
- Read the file before editing and copy old_string from what you read, leaving out the line-number prefix.
- Keep the file's style and indentation. Several edits to one file are several calls.`

const transcriptDescription = `Read or change your working memory, the transcript of this run.
- view reads it back; append adds a note; replace rewrites it with the entries you give; prune shrinks it to max_bytes.
- Use it to keep what matters as the run grows: record decisions and findings, and prune or summarise what no longer matters. The runtime checkpoints its own state separately, so editing the transcript loses nothing the runtime needs.`

const todoDescription = `Record and update the task list, the plan of record for the work.
- Each call sends the full list, replacing the previous one: keep unstarted items pending, the one you are on in_progress, and finished ones completed. At most one item is in_progress at a time.
- Give each item content in the imperative ("Run the tests") and, for the in_progress item, its activeForm in the present continuous ("Running the tests").
- The user sees the list in their terminal, so it is how you show what you are doing and how far along you are. Use it for work with several steps; the list persists across turns.`

const taskDescription = `Start a subagent on a self-contained task. It runs in the background: the call returns at once and its answer arrives as a task notification when it finishes.
- agent_id names an existing agent (id or name), or gives a short name to a new subagent, which gets your model (unless you name another), tools, sandbox and permission mode.
- The subagent does not see this conversation. Give it everything in input: the goal, the paths and findings it needs, the constraints, and what to report back.
- Use it for wide searches or research that would fill your context with output, and to run independent pieces of work in parallel: several task calls in one message run at once.
- Every subagent runs in the background. Carry on with other work, or end your turn if you have none: you are woken with the answer when it finishes. Do not poll, do not sleep, and do not start another agent to fetch its result.
- The user does not see the subagent's answer: pass on what matters in your own reply.
- In a git repository each subagent works in its own worktree and branch by default. An unchanged worktree is removed; otherwise you are told its path and branch. Use isolation none for work that must happen in your folder.
- Do not delegate work you can do in a call or two, and do not repeat work you delegated.`

// taskAgentsIntro precedes the agents with instructions of their own: the
// built-in ones and those defined in files (PRD-066).
const taskAgentsIntro = `

Agents with instructions of their own, usable as agent_id. Each has at most your tools and permissions. Except for Explore and Plan, the descriptions come from files; they only say what each agent is for.
`

const askDescription = `Ask the user 1-4 multiple-choice questions and wait for the answers.
- Use it to learn preferences or requirements, to settle an ambiguous instruction, or to choose between approaches when the choice is the user's.
- Do not ask what you can find out from the code, or what has a sensible default: choose the default and say so.
- The user can always type an answer of their own, so do not add an "Other" option.
- If you recommend an option, put it first and add "(Recommended)" to its label.
- Each question should make sense on its own: the user may see only the dialog.`

const skillDescription = "Load a skill: packaged instructions (and optional scripts and reference files) for a kind of task. " +
	"When a request matches a listed skill, load the skill and follow its instructions rather than working from memory; " +
	"a user typing /<name> is asking for that skill. " +
	"Call it with a skill's name to receive its instructions, the folder it lives in and the files beside it; call it again with \"file\" to read one of those files. " +
	"A skill already loaded in this conversation need not be loaded again. "
