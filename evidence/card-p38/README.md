# Card P38: the rest of the result of `-p`

The real program in tmux with a stand-in model on this computer, in bypass mode. The
model starts a subagent in the background, which needs eight seconds, answers, and
answers again when the subagent has ended. Each file is there as `.txt` and, with colours,
as `.ansi`.

| File | What it shows |
| --- | --- |
| `01-text-and-what-it-waits-for` | After five seconds stderr names the work the run stays open for |
| `02-json-earlier-results-and-window` | `earlier_results`, `ttft_ms`, and `contextWindow` in `modelUsage`; the line is on stderr, the file has only JSON |
| `03-init-line` | `skills`, `output_style` and `onlybash_version` in the first line of stream-json |
| `04-a-skill-that-cannot-build-its-prompt` | A skill whose command fails: exit code 1. This was so before the card |
| `05-errors` | The same with `--output-format json`: `errors` |
| `06-waiting-60-columns` | The first one in 60 columns |
