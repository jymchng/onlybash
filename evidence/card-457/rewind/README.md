# /rewind before a summary, and without generated files (card #457)

The built program in tmux with a real model, in a project without `.gitignore`: a prompt that adds a function and runs the
tests, a second one like it, `/compact`, and a question.

- `00`: before. The list has the summary and the question only.
- `01` to `03`: now it has all three prompts, each with the two files that it changed; Python's `__pycache__` is there
  and not counted. The menu for the first one, and the files that it would put back.
- `04` to `07`: going back to the second prompt, at 60 and 100 columns. The first one and its answer are back.
- `08`: asked afterwards, the model knows the first prompt and that `mul` is gone.
