# Scripts that only edit files of the project (card #457)

`python3 - <<'EOF' … EOF` that rewrites a file asks in accept-edits mode, although the same change through the
edit tool does not. Can OnlyBash tell such a script from others? Read and tried on 28 December 2026.

**Claude Code** ([permission modes](https://code.claude.com/docs/en/permission-modes.md)): accept-edits mode approves edits
and `mkdir`, `touch`, `rm`, `rmdir`, `mv`, `cp` and `sed`, for paths in the working directory. Interpreters are not
among them. The question about a command offers "Yes, and switch to auto mode".

**Not from the text.** This script names one file of the project and uses only the standard library:

```python
import re
s = open("a.txt").read()
open("a.txt", "w").write(re.sub("one", "two", s))
```

- `python3 -` looks for modules in the current folder first. With a `re.py` in the project, the same text runs that
  file, with all your rights (tried: a `re.py` that prints a line, and the line was there). So do `sitecustomize`, `PYTHONSTARTUP`-like variables and a `python3` of the project's `.venv`.
- `a.txt` can be a link to a file elsewhere, made by an earlier step or by the script itself.
- A name can be put together (`open(".gi" + "t/hooks/pre-commit", "w")`), and `getattr`, `exec` or `__import__` reach the rest.
  Allowing only a list of harmless forms means writing an interpreter for each language, and it does not help with the first point.

**What does work** is to have the kernel hold the script in the project: `"sandbox": {"mode": "workspace-write", "autoAllow": true}`
runs commands that stay inside without a question ([Command sandbox](../../docs/configuration.md#command-sandbox)). Or auto mode, where a model reads the script.
OnlyBash therefore keeps asking. `Yes, and switch to auto mode` at the question (card #458) is the way out for someone who is asked often.
