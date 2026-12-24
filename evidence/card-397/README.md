# Card 397: local models found by themselves

The real program in tmux at 100 and 60 columns, with stand-in servers. The four local
providers point at free ports of 127.0.0.1, so that nothing else on the machine is asked.
`before-*` is dev at 7bd1d86f, `after-*` this branch.

Typed: `/model`, Page Up, ctrl+s, then `/model` again.

- `before-*`: Ollama runs (`01`) and has just stopped (`02`): dev still says "ready · 3 models", and calls
  the program at vLLM's address, which is no model server, a ready vLLM.
- `after-*/01` a stand-in for Ollama runs, and a program that is no model server has vLLM's address.
- `after-*/02` the cursor on the first local model. `after-*/03` after ctrl+s: switched (this session only).
- `after-100/04` the same list after the window became 60 columns wide.
- the last one: Ollama stopped, LM Studio runs without a model.
- `after-off`: with `"localModelDetection": false`.
