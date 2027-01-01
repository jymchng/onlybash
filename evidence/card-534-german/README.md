# The first minute in German, and one voice (card #534)

The built program in tmux, 100 and 60 columns, in English and in German. No real model was asked. Paths of the test folders are shortened to `/tmp`.

| File | What was typed | What it shows |
|---|---|---|
| `first-minute/trust-100.txt`, `first-minute/trust-60.txt` | `onlybash` in a new git repository; `ja` and enter; ↓; enter | the question about the folder, that text is no answer, the yes, and the question about files from outside the folder |
| `first-minute/trust-plain-100.txt`, `first-minute/trust-plain-60.txt` | `onlybash` in a folder without git that has settings; enter on the no | the other kind of the question, and the first screen |
| `first-minute/sign-in-100.txt`, `first-minute/sign-in-60.txt` | the first start with no provider; ↓ to the last row, enter | how to sign in, and the list of providers |
| `first-minute/warnings-100.txt`, `first-minute/warnings-60.txt` | `onlybash --safe-mode --tools Bash,Foo` in a repository that sets `interfaceLanguage` and `sandbox`, with two variables set | the warnings on the first screen; the repository's `interfaceLanguage` does not count |
| `first-minute/note-100.txt`, `first-minute/note-60.txt` | `onlybash` with `LANG=de_DE.UTF-8` and no `interfaceLanguage` | the one line that German is there |

[`one-voice.md`](one-voice.md) is the second reading of all German texts: each one that changed, side by side with the English, by the reason for it.

## Why a call did not run, and why a turn failed

`why/`, with the stand-in model `why_standin.py`: a deny rule `Bash(touch *)`, an approved `PreToolUse` hook, `defaultSessionBudgetUsd` 0.03, `ONLYBASH_MAX_RETRIES=0` so that a failure shows at once.

| File | What was typed | What it shows |
|---|---|---|
| `why/refused-100.txt`, `why/refused-60.txt` | `run: touch x`, `run: ls /nowhere`, `run: rm -rf ../else`; `/permissions` and ←; ctrl+c twice and `onlybash --continue` | refused by the rule, by the hook and by auto mode; the list of them; the conversation opened again, where the reasons are in English |
| `why/failed-100.txt`, `why/failed-60.txt` | `status 401`, `status 503`, `half`, `status 402`, `run: echo one`, `run: echo two` | the key is refused, the provider is overloaded, an answer breaks off, the credit is used up, the budget of the conversation is used up |
