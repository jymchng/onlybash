# `/effort` (card #539, 2026-12-30)

Claude Code **v2.1.355** in tmux, with throwaway settings, at 100, 80, 60, 50 and 40 columns; only its
screen was looked at (`capture-pane -p` and `-e -p`). OnlyBash's screens, before and after, are in
[evidence/card-539-look](../../evidence/card-539-look/README.md).

## The slider

```
  Effort

         Faster                             Smarter
         ──────────▲───────────────────────────────      Ultracode  off
         low     medium     high     xhigh      max      tab to toggle

  ←/→ to adjust · s to use this session only · enter to save · esc to cancel
```

| What | Seen | OnlyBash |
| --- | --- | --- |
| Faster, Smarter | the terminal's own colour | same |
| `▲`, `Ultracode` | bold | same |
| the other levels, the line, `off`, the hint | dim (colour 248) | dim as everywhere in OnlyBash (245) |
| the chosen level, dark theme (256 colours) | bold; low 220, medium 114, high 153, xhigh 147, max a letter each 210, 216, 222; xhigh and max shimmer | the same colours, at rest |
| the chosen level, light theme | low 130, medium 29, high 63, xhigh 129, max changes | low, medium, high and xhigh the same; max 160, 130, 29 |
| `NO_COLOR` | no colour and nothing bold | same |
| on `max` | `May use excessive tokens resulting in long response times or overthinking. Use sparingly for the hardest tasks.` and the hint `←/→ to adjust · enter to use this session only · esc to cancel` | same |
| ultracode on | `Ultracode  on` in the colour of xhigh; `Ultracode: dynamic workflows on every task` right below the levels; the hint has only `enter to use this session only` while the level is unchanged | same |
| 60 columns | the switch in two centred lines below; the hint wraps | same |
| 40 columns | `‹ medium ›` in place of the line, `low ›` and `‹ max` at the ends | same |
| `esc` | `❯ /effort` with `⎿  Cancelled` | same |

## Elsewhere

| What | Seen | OnlyBash |
| --- | --- | --- |
| `/effort high` | `Set effort level to high (saved as your default for new sessions): …` | `… (saved as your default for MODEL in new sessions): …`, as it is saved for the model |
| `/effort max` | `Set effort level to max (this session only): …` | same |
| `/effort auto` | `Effort level set to auto` | same |
| `/effort status` | `Current effort level: max (…)`; `Effort level: auto (currently medium)` | the same, and where the level comes from |
| `/effort ultracode` | `Ultracode on (this session only): dynamic workflows on every task. Effort stays medium.`; `Ultracode off. Effort stays medium.`; from the slider with another level `… · Ultracode on` behind it | same |
| `/effort ` with a space after it | a list of the levels, each with what it is for, above the same dim hint | same ([below](#the-list-after-a-space)) |
| ultracode on | a spark in the logo and `ultracode` in the line above the prompt | `ultracode` in the notice at the start and in the line below the prompt |
| `/effort turbo` | `Unknown option: turbo. Options: low, medium, high, xhigh, max, auto, ultracode [on\|off]` | taken, as a level of the provider's own; a slip or a sentence gets this answer |
| a new session | `◐ medium · /effort` at the right above the prompt after about a second, gone after about five; typing leaves it. `○` low, `●` high, `◉` xhigh, `◈` max. The same after each change, with `· ultracode` when that is on | same, from the start; `auto` where the model's own level is not known |
| the first line | `MODEL with high effort` once a level is set, changed in place; without it after `/effort auto` | same |

`Custom…` in the slider is OnlyBash's own: Claude Code takes no other word. It stands below the rest,
so that the rest is where it is in Claude Code.

The browser page offers the same levels up to `maxEffortLevel`, with descriptions of its own, and does not
mark one that a Claude model takes as a lower one: it says that below the list. `/config` has no row for the
level; its search for "effort" leads to the model. Claude Code's `/config` was not compared.

## The list after a space

`/effort ` in Claude Code 2.1.355, at 100, 60 and 40 columns; the screens are in
[evidence/card-539-arguments](../../evidence/card-539-arguments/README.md).

| What | Seen | OnlyBash |
| --- | --- | --- |
| rows | `low`, `medium`, `high`, `xhigh`, `max`, `auto` (`Use the default level`), `ultracode` (`Dynamic workflows on every task, this session only`) | same; only those the model takes, one that runs as another says so, and none above `maxEffortLevel`, with a line that says it |
| size | five lines at most, two for one row; the second ends in `…`; two rows before the marked one where there is room | same |
| colour | rows dim, the marked one wholly in the accent colour with `❯` | same |
| at first | no row is marked: `Enter` sends the text, which opens the slider; `Tab` completes the first row | same |
| `↓` on the last row, `↑` with none or the first marked | goes round | same |
| `Enter` on a marked row, `Tab` | runs it; completes it and closes the list | same |
| letters | the rows that start with them; a word in full closes the list, so does one that fits none | same |
| `Esc` | closes it until something is typed | same |
| `/effort m` and `Enter` | `Unknown option: m. …` | taken as a level of the provider's own, as every other word is |

Other commands with a list of this kind in Claude Code: `/config` (the keys, then their values), `/mcp`, `/plugin`, `/color`, `/model`,
`/tui` and `/code-review`. Without one: `/autocompact`, `/context`, `/export`, `/fast`, `/focus`, `/goal`, `/loop`, `/output-style`,
`/resume`, `/sandbox`, `/theme` and the rest that were tried. OnlyBash has it for `/effort`; `argumentsOf` in `internal/tui/arguments.go`
is where another command gets one.
