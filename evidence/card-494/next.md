# What a person on a phone misses next

A proposal for the browser UI (`onlybash web`), before anything of it is built. Read on 29 December 2026:
[Remote Control](https://code.claude.com/docs/en/remote-control.md) and
[Claude Code in the cloud](https://code.claude.com/docs/en/claude-code-on-the-web.md). Nothing here was tried in those products.

| From the phone | Remote Control | Cloud sessions | `onlybash web` today |
|---|---|---|---|
| Read, send, answer questions, stop | yes | yes | yes |
| Diff of the changes | of the branch and what is not committed | of the branch, with comments on lines and another branch to compare | only the edits, one by one, in the conversation |
| Pictures and files with a message | photos to the model, other files as `@` references | not on that page | no |
| New conversation | in a folder that the computer made available | in a repository | no |
| Push when it needs a decision or a long task ends | through the Claude app | not on that page | no; a `Notification` hook can call a service of your own |
| Model, effort | yes | not on that page | no |
| Permission mode | set when the server starts; from the phone not on that page | yes, also while it runs | shown; changed in the terminal only |
| Fork, archive, delete, share | fork | archive, delete, share | no |

## The order

**1. What the conversation changed.** Asked first on a phone: is it right? The daemon has it already
(`GET /v1/sessions/ID/diff`, the kept turns together or one of them). A list of files with `+` and `-`, a file opens its diff.
Only reading. It shows no file that the turns did not change, but it shows whole lines around a change, which the page did not
have before: the safety review decides whether files that hold secrets (`.env`, keys) are named without their contents.

**2. Pictures with a message.** A photo of a screen, or a screenshot, is what a phone has and a terminal does not. JPEG, PNG, GIF
and WebP, checked by their bytes and made small by the code that the terminal uses. The server's limit per request (256 KB) has to be
raised for this one address only. Not other files: those would be written into the project.

**3. A new conversation in a folder that is known.** This widens what a browser may do, so it is off until the person sets it
(user or managed settings, not a project's). Only folders that are trusted and have a conversation in the list, chosen by that
conversation, so that no path comes from the browser. Mode `manual`, whatever the default is; model and agent as in a new terminal.

**4. A notification when a question waits.** Wanted most, and the hardest to do well:
- While the page is open: the number in the title, and a short vibration. No permission, no other address. Goes with 1.
- With the page closed a phone is reached only through the push service of its browser's maker, over HTTPS, and on an iPhone only
  for a page added to the home screen. The computer would send to another address, which OnlyBash's page never does today. It can be
  encrypted for the browser and say no more than "a question waits", but it is a decision for the person: a setting, off.
- Until then: docs/web.md shows a `Notification` hook that calls a service the person chooses.

**Not now.** The permission mode from the browser: a stolen phone could loosen it. Tightening it alone is little use. Model and effort: seldom
changed on the way. Archive, delete and share: deleting is the person's at the terminal ("What only you can do").

Each of 1 to 3 is a pull request of its own, with its failing tests first; the safety review sees the design of each before it is built.
