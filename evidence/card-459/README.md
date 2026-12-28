# Card 459: an answer that breaks off

The built program in tmux, with `standin.py` (here) as the model: a server for the Anthropic and the OpenAI protocol that
breaks off where the prompt says. A temporary home, no key, no network. 01 is dev at 13394fe9, the rest is this branch
with the pull request for the silent provider on top. `.txt` is the plain screen, `.ansi` the same with colours.

| File | Typed | Shows |
| --- | --- | --- |
| 01 | `cut always please` | before: a raw error; the part is on the screen only, the next request does not have it |
| 02 | `please cut and show it` | the text broke off once and was asked for again |
| 03 | `toolcut run: echo ran >> marks` | the call broke off in its arguments and was asked for again; the file has one line |
| 04, 05 | `cut always please` | while it is tried again, and after five tries |
| 06 | `continue` | the conversation goes on; the request holds the kept part |
| 07 | (window made 60 wide) | the same, narrow |
| 08 | `onlybash -p "cut always once"` | the part on stdout, the error on stderr |

The requests the stand-in noted for 05 and 06 (u: user, a: assistant, t: tool result):

```
10:03:56 openai n=5 tool=False roles=u/a/u/a/t/a/u last='cut always please'
10:04:01 openai n=1 tool=False roles=u/a/u/a/t/a/u/a/u last='continue'
openai, before: roles=u/u last='what did you say before?'
```

## A provider that sends nothing

Same stand-in; at `standin.localhost` for 12 to 16, so that it does not count as a provider on this computer.

| File | Typed | Shows |
| --- | --- | --- |
| 11 | `nothing please` | before: 24 seconds without a word |
| 12, 13 | `nothing please` | after 20 seconds the line is there, and counts down |
| 14 | (window made 60 wide) | the hint has a row of its own |
| 15, 16 | `slow please` | headers and then nothing for 26 seconds; the line goes when data comes |
| 17 | `nothing please` | a provider at 127.0.0.1, Anthropic's protocol |
