# The interface in another language (card #496)

The built program in tmux, 100 and 60 columns, in English and in German. No model was asked.

| File | What was typed | What it shows |
|---|---|---|
| `frame/footer-100.txt`, `frame/footer-60.txt` | `/config interfaceLanguage=en` (or `de`), then shift+tab three times | the first part of the texts: the footer in auto, manual, accept edits and plan mode. The rest is still English |
| `prompt/prompt-100.txt`, `prompt/prompt-60.txt` | ctrl+c; a command that takes nine seconds and fails; a second message meanwhile; ctrl+r | the prompt line, the working line with its tip, a waiting message, the lines about a turn, the search in earlier prompts. The answers come from a stand-in model |
| `commands/commands-100.txt`, `commands/commands-60.txt` | `/`, `/re`, `?`, `/help` and its second tab | the descriptions of the commands and the shortcuts |
| `settings/settings-100.txt`, `settings/settings-60.txt` | `/status`; `/config`, then `mod`; `/usage`; `/stats`; `/permissions` and a new rule; `/config` with a wrong value | the sheets of settings and permissions; an empty home folder, so without figures |
| `agents/agents-100.txt`, `agents/agents-60.txt` | a command moved to the background with ctrl+b; `/tasks` and its page; `/workflows`; `/resume`; ← and `?` in the hub | background work, the list of conversations and the agents hub |
| `panels/panels-100.txt`, `panels/panels-60.txt` | `/mcp`, `/hooks`, `/skills`, `/plugin` with all tabs, `/plugin install ./demo` | the panels in both languages; the two pages that ask for an approval are English as a whole |
| `goals/goals-100.txt`, `goals/goals-60.txt` | `/rewind` up to restored files, `/export`, `/goal` | the panels in English, then in German |
| `sheets/sheets-100.txt`, `sheets/sheets-60.txt` | `/diff`, `/theme`, `/sandbox`, `/autocompact`, `/effort`, `/changelog`, `/btw`, `ctrl+o` | the panels in English, then in German |
| `answers/answers-100.txt`, `answers/answers-60.txt` | `/context all`, then small commands in a row, `/scroll-speed`, `/clear` | their answers in English, then in German |
| `answers/reader-100.txt` | `onlybash --ax-screen-reader`: a turn, `/` and two rows down, `/theme`, a second message | screen reader mode in English, then in German |
| `numbers/numbers-100.txt`, `numbers/numbers-60.txt` | `/stats`, `/usage`, `/context`, `/schedule add` answered with y or j, `/schedule` | numbers and dates in English, then in German |
| `questions/side-by-side.txt` | drawn by the test `TestQuestionsInGerman` at 78 columns | 25 kinds of question, English left, German right |
| `questions/questions-100.txt`, `questions/questions-60.txt` | a command that writes elsewhere, tab with a comment, esc; another command answered with 2 | the same questions in English, then in German |
| `approvals/approvals-100.txt`, `approvals/approvals-60.txt` | `/hooks`, enter, Approve; `/plugin install ./demo`, enter | both pages and what follows, in English, then in German |
| `approvals/hooks-side-by-side.txt` | drawn by the test `TestHookPagesInGerman` | every kind of hook, English left, German right |
| `rest/rest-100.txt`, `rest/rest-60.txt` | `/compact`, `/effort high --session`, `/model`, `/memory`, `/exit` while a goal is active, then Leave | each screen in English, then in German; the last lines, under the closed screen, are English in both |
