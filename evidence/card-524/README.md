# Card #524: a piece of work done only in the browser

The real program with a stand-in model on the same computer and the installed
Chromium, at 390x844 (dark) and 1280x800 (light): start a conversation, answer
a question, allow three commands, look at the changes, stop, go on, find an
older conversation among 134. `before-*` is the program without this card,
`after-*` with it.

## Where one had to go to the terminal

How often is an estimate from this walk, not a count over many people.

| What | How often a person meets it | Now |
| --- | --- | --- |
| Finding a conversation by what was said in it | every day | search above the list |
| Going back to an earlier message | most days | under "⋯", with what would happen before the button |
| The plan and the task list after the turn, or after loading the page again | most days | beside the answer, on a phone above the message line |
| What it cost | most days | under "⋯" |
| Another model or effort | some days | under "⋯", models of the same provider |
| A name for a conversation | some days | under "⋯"; one that begins in the browser gets a title by itself |
| "Yes, and don't ask again" at a permission question | several times in each piece of work | **missing**: what needs a yes was to stay as it is |
| Another permission mode, or starting in another than manual | most days | **missing**, for the same reason |
| Slash commands, `!` and `@` in the message line | most days | **missing** |
| Model and effort before the first message | some days | **missing**: they can be chosen once the conversation is there |
| On a phone a long permission question covers what came before it | in most pieces of work | **missing**: one scrolls inside the question |
| "Changes" while the first turn still runs | once in a conversation | **missing**: it says that there is no snapshot yet |
| Archiving, pinning, deleting a conversation | once a week | **missing** |
| A model of another provider | seldom | **missing** on purpose: it would get all that was said |
| The first conversation in a folder, and trusting the folder | once for each folder | **missing** on purpose |

## A conversation of 2,000 messages

Work of the page's main thread, from `Performance.getMetrics` with
`timeDomain: threadTicks`, at 390x844. One run each on a computer with a load
of about 28, so differences of a few milliseconds mean nothing.

| Step | Before | After |
| --- | --- | --- |
| open | 74.0 ms (script 3.8, style 11.1, layout 22.2) | 76.5 ms (script 3.7, style 9.8, layout 24.0) |
| a frame, scrolling up 300 px | 3.8 ms (script 0.1, style 0.1, layout 0.2) | 3.1 ms (script 0.0, style 0.1, layout 0.2) |
| read all the rest | 670.4 ms (script 5.6, style 69.9, layout 195.9) | 587.2 ms (script 14.4, style 77.9, layout 176.3) |
| a frame, scrolling down 600 px | 3.8 ms (script 0.1, style 0.0, layout 0.0) | 4.5 ms (script 0.0, style 0.0, layout 0.0) |
| to the end and back to the top | 19.2 ms (script 0.2, style 0.5, layout 1.8) | 18.2 ms (script 0.1, style 0.5, layout 1.8) |
| a letter in the line | 3.0 ms (script 0.1, style 0.2, layout 0.7) | 3.2 ms (script 0.1, style 0.2, layout 0.7) |

It was quick before: the page opens the newest messages and reads older ones
while one scrolls up. So nothing was changed there. On the clock the same
steps took much longer on this busy computer: opening 1.4 and 2.4 s before,
2.2 s after; the middle frame 88 to 92 ms in all of them. That is waiting for
the processor, not work of the page.

## What the walk found in the new parts, and what was done

- After a search the focus was lost when one came back to the list.
- A long name made the page "⋯" wider than a phone.
- Going back: the focus left the choice after each change; at the first message
  the reason was not shown; after files went back the page said nothing.

All of these are fixed, and the page tests check them.

A terminal that has the conversation open while the browser goes back keeps
the old lines on its screen. The conversation itself is cut, and the next turn
shows in both.

`after-plan-*` come from the page test, whose data has markup in it on purpose.
The other pictures come from the real program.
