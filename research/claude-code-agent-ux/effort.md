# `/effort` (card #539, 2026-12-30)

Claude Code **v2.1.355** in tmux, with throwaway settings, at 100, 80, 60, 50 and 40 columns; only its
screen was looked at (`capture-pane -p` and `-e -p`). OnlyBash's screens, before and after, are in
[evidence/card-539](../../evidence/card-539/README.md).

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
| the other levels, the line, `off`, the hint | dim | same |
| the chosen level, dark theme (256 colours) | bold; low 220, medium 114, high 153, xhigh 147, max a letter each 210, 216, 222; xhigh and max shimmer | the same colours, at rest |
| the chosen level, light theme | low 130, medium 29, high 63, xhigh 129, max changes | low, medium, high and xhigh the same; max 160, 130, 29 |
| `NO_COLOR` | no colour and nothing bold | same |
| on `max` | `May use excessive tokens resulting in long response times or overthinking. Use sparingly for the hardest tasks.` and the hint `←/→ to adjust · enter to use this session only · esc to cancel` | same |
| ultracode on | `Ultracode  on` in the colour of xhigh; `Ultracode: dynamic workflows on every task` right below the levels; the hint has only `enter to use this session only` while the level is unchanged | same |
| 60 columns | the switch in two centred lines below; the hint wraps | same |
| 40 columns | `‹ medium ›` in place of the line | same |
| `esc` | `❯ /effort` with `⎿  Cancelled` | same |

## Elsewhere

| What | Seen | OnlyBash |
| --- | --- | --- |
| `/effort high` | `Set effort level to high (saved as your default for new sessions): …` | `… (saved as your default for MODEL in new sessions): …`, as it is saved for the model |
| `/effort max` | `Set effort level to max (this session only): …` | same |
| `/effort status` | `Current effort level: max (…)`; `Effort level: auto (currently medium)` | the same beginnings, and where the level comes from |
| `/effort turbo` | `Unknown option: turbo. Options: low, medium, high, xhigh, max, auto, ultracode [on\|off]` | taken, as a level of the provider's own; a slip or a sentence gets this answer |
| a new session | `◐ medium · /effort` at the right above the prompt after about a second, gone after about five; typing leaves it. `○` low, `●` high, `◉` xhigh, `◈` max | same, from the start |
| the first line | `MODEL with high effort` once a level is set, changed in place; without it after `/effort auto` | same |

`Custom…` in the slider is OnlyBash's own: Claude Code takes no other word. It stands below the rest,
so that the rest is where it is in Claude Code.
