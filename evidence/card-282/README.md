# Card #282: invisible characters are removed from a prompt before it is sent

tmux, a stand-in model that answers with what the request held, invisible characters written as escapes. `.txt` is the plain screen, `.ansi` has the colours (`cat` it). The number at the end of a name is the window's width. The "before" files hold the real invisible characters.

Before: commit 8fe812b (dev). After: this branch.

Pasted: `hid<U+200B>den<U+E0041> text`, Enter. Then `<U+200B>/st<U+E0041>atus`, Enter. Then four lines ending in `hid<U+200B>den`, Enter.

| File | Shows |
| --- | --- |
| 01, 02 | Before: the screen shows "hidden text", the request held both characters |
| 03 | Before: what looks like `/status` went to the model as a prompt |
| 04, 05 | After: the request held `hidden text`, and a line says so |
| 06, 07 | After: `/status` is back in the prompt to be looked at; a second Enter ran it |
| 08 | After: the same in a collapsed paste |
| 09 | After: `onlybash "hid<U+200B>den text"` |
