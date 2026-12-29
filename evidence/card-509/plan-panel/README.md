# The plan beside the conversation (card #509)

The real binary in tmux with a stand-in model, a throwaway home and no account. `.txt` is the screen as text, `.ansi` with
its colours (`cat` it). "Before" is the released 0.8.190, before `/plan open` of card #504.

| folder | window | what |
|---|---|---|
| `before120`, `before60` | 120 and 60 columns | the plan only in the question; `/plan open` sent the word "open" to the model |
| `s120` | 120 columns | the plan beside its question, the keys in its lines, two comments, back at the question, the new plan the agent made from them, the approval, `/plan open` and how it goes on |
| `s100`, `s60` | 100 and 60 columns | the same with the plan on the whole screen |
| `plain` | 120 columns, `NO_COLOR=1` | the chosen line and the comments are told by signs and words |
| `reader` | 100 columns, screen reader mode | one thing at a time: a line is read when it is reached, the comment is typed at the bottom |

[replies-s120.txt](replies-s120.txt) is what the stand-in model was sent: the comments come as the answer of one tool call.
