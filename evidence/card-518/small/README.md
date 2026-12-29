# Small differences, and two repairs (card #518)

The built program in tmux with a stand-in model, at 100 and 60 columns.

- `cache-warning`: the start with `DISABLE_PROMPT_CACHING` set.
- `question`, `after-the-answer`: the model asks a question and calls `bash` in the same reply. After the
  answer the command is not run; the model reads why (`after.txt` was not written).
- `typed-over-rewind`: `/diff` typed at once over the open list of `/rewind`. It was `diff/` before.
- `list-agents-before`: `/list-agents` after `/recap` named the copy that had answered. Such copies are now
  deleted when they have answered.
