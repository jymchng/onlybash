# Card P35: a suggested next prompt, and a recap on return

The real program in tmux with a stand-in model on this computer that reports what it
read from its cache. The terminal's report that it lost the focus was sent as the
terminal sends it. Each file is there as `.txt` and, with colours, as `.ansi`.

| File | What it shows |
| --- | --- |
| `00-first-turn` | No suggestion: they are off until they are turned on |
| `01-config-switches` | Both switches in `/config`, `s` pressed |
| `02-suggestion`, `03-suggestion-60-columns` | The suggestion in grey after the second answer, at 100 columns and after a resize to 60 |
| `04-taken-with-tab-60-columns` | Tab put it into the prompt |
| `05-gone-after-typing` | The prompt was emptied: the suggestion does not come back |
| `06-recap-while-away`, `07-recap-60-columns` | The recap, three minutes after the third answer without focus, at 100 columns and after a resize to 60 |
| `08-usage` | Both are in the sums of `/usage` |
| `09-print-mode` | `-p --prompt-suggestions` with stream-json: the last line |
| `requests.txt` | How each request compares with the one before it: a suggestion and a recap repeat all of the last request, so the provider's cache holds |
