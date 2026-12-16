# Keyboard map

Only verified behaviour is listed as **O** (observed). **D** marks a key
taken from the documentation and not pressed during the study.

## Claude Code

| Context | Key | Effect | Status |
| --- | --- | --- | --- |
| Prompt (empty), panel visible | `↓` | Focus the agent panel, selecting the viewed row | O |
| Panel | `↑` / `↓` | Move the selection; `↑` from the first row returns to the prompt | O |
| Panel, agent row | `Enter` | View that agent | O |
| Panel, main row | `Enter` | Return to the main transcript | O |
| Panel, agent row | `x` | Stop a running agent / dismiss a finished row | O (hint) / D |
| Panel | `Esc` | Return focus to the prompt; the view is kept | O |
| Viewing an agent | typing + `Enter` | Send to that agent (resumes it) | O |
| Viewing an agent | `Esc` | Stop the agent (footer `esc to stop`) | O (hint) / D |
| Viewing an agent | `Ctrl+X Ctrl+K` | Stop all agents | O (hint) |
| Anywhere | `Ctrl+O` | Expand the latest agent output / message | O (hint) |
| Prompt (empty) | `←` | Background the session and open the agents hub | O |
| Backgrounding notice | `→` | Stay here | O (hint) |
| Hub | `Enter` / `Esc` | Open the selected session / return | O (hint) |
| Hub | `?` | Shortcut sheet | O |
| Hub | `ctrl+x` | Stop (remove) a session | O (hint) |
| Hub | `ctrl+r`, `ctrl+s`, `ctrl+t`, `ctrl+f`, `ctrl+j`, `alt+1`, `alt+↑/↓`, `@`, `space` | rename, switch views, pin, find, newline, open, jump groups, mention, reply | O (sheet) |
| `/tasks` | `↑/↓`, `Enter`, `Esc` | Navigate, view or expand, close | O |
| Foreground agent | `Ctrl+B` | Move to the background | D |
| Teams panel | `Ctrl+T` | Toggle the task list | D! |

## EVRA (implemented)

| Context | Key | Effect |
| --- | --- | --- |
| Prompt (empty), panel visible | `↓` | Focus the panel, selecting the viewed row |
| Panel | `↑` / `↓` / `Enter` / `Esc` | As in Claude Code |
| Panel, agent row | `x` | Stop a live agent / dismiss a finished row |
| Panel, main row or viewed row | `x` | Leaves the panel and types `x` (as documented for Claude Code) |
| Viewing an agent | typing + `Enter` | Continue that agent's session (`was resumed by the user`) |
| Viewing a live agent | `Esc` | Stop it (footer `esc to stop`) |
| Viewing a finished agent | `Esc` | Return to main (**EVRA choice**; Claude Code's behaviour was unobserved) |
| Main, turn running | `Esc` | Interrupt the turn (the footer always advertised this; it was not wired before) |
| Anywhere with agents | `Ctrl+X Ctrl+K` | Stop all live agents |
| Prompt | `Ctrl+O` | View the latest subagent (**EVRA**: there is no collapsed output to expand) |
| Prompt (empty) | `←` | Open the hub; a non-empty prompt keeps cursor movement |
| Hub | `↑/↓`, `Enter`, `Esc`/`→`, `Ctrl+X`, `?`, typing + `Enter` | Select, open (the current session returns to main), close, stop, shortcuts, start a new session |
| `/tasks` | `↑/↓`, `Enter`, `x`, `Esc` | Navigate, view or expand "Earlier", stop a running row, close |
| Mouse | click a panel row / `← N agents` | View the agent / open the hub |

No new binding conflicts with an existing EVRA key. `ctrl+s` (the old
"open next subagent") was removed in favour of the panel.

## Send now

| Context | Key | Effect |
| --- | --- | --- |
| Main, turn running | `Ctrl+X Ctrl+S` (or `Ctrl+Enter`) | Send queued prompts into the running turn at its next tool boundary: prompts are posted to the turn's inbox and a foreground shell moves to the background; the turn and shell are not cancelled (`2.1.281`+; docs study, not pressed live) |
| Agent view, agent working | `Ctrl+X Ctrl+S` | Same for that agent's turn; its running command moves to the background (`2.1.286`) |

## Slash completion and argument hints

| Context | Key | Effect |
| --- | --- | --- |
| Composer, `/` opening a word anywhere | `Tab` / `Right` (on ghost) | Accept the highlighted command, replacing only the `/token`; mid-prompt keeps the words around it (COMP-15; probed 2.1.347) |
| Whole-draft command name + space | — | Dim argument hint follows the prompt (`/goal  [<condition> | clear]`, `/deploy  [env]`); clears on the first argument character (COMP-16; probed 2.1.347) |

| Composer | `/compact @`, `/goal @` | mention picker after a command; `@` then filter, `Enter` / `Tab` accept | O (2.1.347 probe) |
| Composer | `Tab` | also accepts the highlighted `@` mention | O |
