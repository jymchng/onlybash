# The interface in another language (card #496)

The built program in tmux, 100 and 60 columns, in English and in German. No model was asked.

| File | What was typed | What it shows |
|---|---|---|
| `frame/footer-100.txt`, `frame/footer-60.txt` | `/config interfaceLanguage=en` (or `de`), then shift+tab three times | the first part of the texts: the footer in auto, manual, accept edits and plan mode. The rest is still English |
| `prompt/prompt-100.txt`, `prompt/prompt-60.txt` | ctrl+c; a command that takes nine seconds and fails; a second message meanwhile; ctrl+r | the prompt line, the working line with its tip, a waiting message, the lines about a turn, the search in earlier prompts. The answers come from a stand-in model |
| `commands/commands-100.txt`, `commands/commands-60.txt` | `/`, `/re`, `?`, `/help` and its second tab | the descriptions of the commands and the shortcuts |
| [settings/](settings/) | `/status`, `/config` (also its search and a wrong value), `/usage`, `/stats`, `/permissions` and a new rule, English and German, at 100 and 60 columns |
