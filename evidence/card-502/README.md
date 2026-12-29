# Card #502: every provider carries a whole turn

The real program (tmux, 100 and 60 columns) against two stand-ins on this machine, written from
the providers' public documentation. There was **no account and no request to a real provider**.
`.txt` is the screen as text, `.ansi` with colours. Paths are shortened to `/work`. The pages that
were read, and the day, are in [docs/providers.md](../../docs/providers.md).

One stand-in is OpenAI's Responses API: it refuses a call that comes back without its encrypted
reasoning. The other is Mistral's Chat Completions: it refuses a call's id that has not nine
letters and digits, and `max_completion_tokens`.

| Files | What they show |
| --- | --- |
| `01-two-calls-with-thinking` | thinking, two commands at once, and the answer to their results |
| `02-moved-to-mistral` | `/model` to the other provider in the same conversation: a call and its result there |
| `03-and-back` | `/model` back again, and two more commands |
| `04-a-model-without-tools` | `/model` marks a model whose list entry says that it takes no tools |
| `05-what-the-stand-ins-got.txt` | the items and messages of each request; a refusal would be a line with 400 |
| `06-doctor.txt` | `onlybash doctor` with that model |
