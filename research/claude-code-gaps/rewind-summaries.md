# Summaries in the rewind menu (card P14)

From Claude Code's public documentation (`checkpointing`, "Rewind and summarize")
and its changelog, read on 24 December 2026.

- After a prompt is chosen, the menu has: Restore code and conversation, Restore
  conversation, Restore code, Summarize from here, Summarize up to here, Never
  mind. The two code rows are there only when files changed since.
- "Summarize from here" puts the prompt back in the input; "Summarize up to here"
  leaves the input empty. The rest of the messages stays as it is, files too.
- On a highlighted Summarize row one types what to mind, where it reads "add
  context (optional)". The row's number summarizes at once, without it.
- "The original messages stay in the session transcript, so Claude can still
  reference the details." A "Summarized conversation" marker stands where they were.
- Esc cancels the summary (changelog).

Undoing a summary is not documented there; `/rewind undo` does it here.
