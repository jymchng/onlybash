# Commands as the prompt of `-p` (card #477)

The built program in tmux, 100 and 60 columns wide, with a stand-in model with
two models that writes a line for every request. `walk.sh` makes the captures.

- `01`: `/model`, `/effort`, `/rename`, `/mcp` and `/config key=value` end with
  exit code 0, and no request was made (`wc -l` says 0).
- `02`: an unknown model or level, a level that holds for one run only, a
  command that only the terminal has, and a setting that decides what may run:
  exit code 1, nothing saved.
- `03`: what is in the settings file, the next `-c -p hi` on the new model, and
  `/model` without a conversation, which names the one it opens.
