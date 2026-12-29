# The page of the browser UI (card #475)

* `phone/` (390 px, dark, touch) and `desk/` (1280 px, light, keyboard): the page against the stand-in of
  `internal/webui/standin_test.go`, walked by `internal/webui/testdata/walk.mjs`. `walk.txt` lists the steps.
* `built-program/`: `onlybash web` as built, with a real daemon, a terminal in tmux at the same conversation and a
  phone-sized Chromium. The model is a local stand-in. `.txt` and `.ansi` are the terminal, `.png` the page.

No key, no account and no network. The browser can reach no address but this computer's.
