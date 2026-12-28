# The rows that said "same" (card #477)

The built program with a stand-in model, one run for each row of docs/parity.md
that said "same" and named no test. `rec.py` is the stand-in: it writes down each
request, and `call: TOOL JSON` in a prompt makes it call that tool. `look.py`
says what the last request had. Each `.txt` is the output of the script beside it.

- `flags`: the flags of the command line.
- `rules-and-hooks`: hooks, settings, permission rules and modes, `--agent`.
- `keys-and-mcp`: keys in the prompt, MCP servers, `agents`, `daemon`, `respawn`.
- `commands-and-limits`: bundled skills with `-p`, output limits, stream-json.

What was wrong is repaired (`evidence/card-477-repairs`), or corrected in
docs/parity.md with the number of its card.
