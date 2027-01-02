# Skills in the window, with a real model (card #541)

gpt-6-luna over a ChatGPT login, 1 January 2027, throwaway homes, auto mode, 100 columns. Each skill asks for three lines
with a code of its own; the codes are not in the prompts. "Followed" is read from the transcripts and the files. One
run each where nothing else is said.

| Skill | Prompt | Found | Loaded | Followed to the last step |
| --- | --- | --- | --- | --- |
| in `~/.onlybash/skills`, by its description | Write a note about the meeting of today … | yes | by the model | yes |
| in `~/.claude/skills` | `/bug-report The export is slow` | yes | typed | yes |
| named in a sentence; in `.claude/skills` of the folder above the one it was started in | Please use /release-note for … | yes | by the model | yes |
| two in one message | `/bug-report /release-note The export button …` | yes | both | 1 of 2: the model wrote one of the two answers. With "give me both, one after the other" it wrote both |
| in the project's `.onlybash/skills` | Write a status mail … | yes | by the model | yes |
| in `.claude/skills` of the folder it was started in | Write an app store entry … | yes | by the model | yes |
| in a folder below (`web/.claude/skills`) | Look at web/index.html … | with the file | by the model | yes |
| of a plugin | `/ops:handover …` | yes | typed | yes |
| of `--add-dir` | Write a price notice … | yes | by the model | yes |
| a linked folder | Write a FAQ entry … | yes | by the model | yes |
| `paths: "**/*.sql"` | Read db/orders.sql and review the table | with the file | by the model | yes |
| `!` command and `$ARGUMENTS` | `/version-line faster export` | yes | typed | yes, with the command's output |
| one that starts another | Write the weekly report … | yes | both by the model | yes, both |
| in an agent file (`skills: bug-report`) | Use the writer agent … | yes | with the agent | yes |
| written while the program runs | Write a note of thanks … | yes | by the model | yes |
| changed while the program runs | `/thanks-note …` | yes | typed | yes, the new text |
| a rule for every answer and for a file's format | `/pelican-house`, then 19 prompts | yes | typed | 19 of 19 answers read (one more was already in the summary), the file exact: through 13 prompts, an automatic compaction, `--continue` and a change to gpt-5.6-luna |
| `context: fork` | `/risk-view …` | yes | typed or by the model | see the pull request of its own |

## Sixty skills

60 skills with descriptions of about 900 characters, named `draft-…`, `check-…` and `translate-…` for 20 kinds of text.
Before, the model saw the first 17 or so by name and no others.

| Prompt | Right skill | Before | After |
| --- | --- | --- | --- |
| Our warranty text has to be in French … | `translate-warranty` | `check-warranty` | `draft-warranty` |
| Put the roster into Spanish … | `translate-roster` | `check-roster` | right |
| Write a menu for Friday … | `draft-menu` | `check-menu` | right |
| Is this tender complete … | `check-tender` | not tried | right |

- `01-skills-panel-with-60-skills`, `02-the-same-at-60`: `/skills` says that descriptions are shortened
