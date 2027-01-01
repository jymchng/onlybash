# The list of levels after `/effort ` and a space

The real programs in tmux. `claude-code-*` is Claude Code v2.1.355, cut to what stands below the last reply; the rest is this
branch with a stand-in for the model. `.ansi` has the colours, the number is the width in columns. What was compared:
[research/claude-code-agent-ux/effort.md](../../research/claude-code-agent-ux/effort.md#the-list-after-a-space).

| File | Typed | Shows |
| --- | --- | --- |
| `*-open-*` | `/effort ` | the list, no row marked |
| `*-down4-*`, `*-down5-*`, `*-down7-*` | `↓` four, five and seven times | `xhigh`, `max` and `ultracode` marked |
| `*-m-*` | `/effort m` | `medium` and `max` |
| `onlybash-chosen-100` | `/effort m`, `↓`, `Enter` | `medium` is set |
| `limit-100`, `limit-max-100` | `/effort `, then `max`, with `"maxEffortLevel": "high"` | no level above it, and a line that says so |
| `reader-down4-100` | `↓` four times with `ONLYBASH_AX_SCREEN_READER=1` | each marked row in words |

Before this change OnlyBash showed the dim hint `[low|medium|…]` only.
