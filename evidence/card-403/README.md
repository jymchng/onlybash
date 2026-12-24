# Card #403: the frontmatter and variables of skills

A stand-in model that says which model and effort it was asked with, and a home folder of its
own, `/tmp/ob-403/w/home`. Before: commit 156955fd. After: this branch.

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `/deploy main` | before: `${CLAUDE_SKILL_DIR}` is empty, so the script is not found and the skill stops |
| 02 | `/skills` | before: nothing about the fields that do nothing |
| 03 (100 columns), 07 (60) | `/deploy main` | the script runs; the turn has the skill's model and effort; `$branch` is filled, `$target` is empty |
| 04 | `hello again` | the next turn has the conversation's own again |
| 05, 08 | `/far`, whose model is not there | it is said, and the turn uses the conversation's |
| 06, 09 | `/skills` | the fields without effect, under the skill |
| 10 | nothing | the same after the window went from 60 to 100 columns |

The skill `deploy`:

```markdown
---
description: Deploys a branch.
when_to_use: Use when asked to ship.
arguments: branch target
model: small-1
effort: high
paths: "deploy/**"
allowed-tools: Bash(sh ${CLAUDE_SKILL_DIR}/scripts/check.sh *)
context: fork
metadata:
  team: web
---
Deploy $branch to [$target].
!`sh ${CLAUDE_SKILL_DIR}/scripts/check.sh $branch ${CLAUDE_EFFORT}`
Skill: ${CLAUDE_SKILL_DIR}
Project: ${CLAUDE_PROJECT_DIR}
```
