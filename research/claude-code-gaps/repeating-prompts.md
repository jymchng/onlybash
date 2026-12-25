# `/loop` and reminders in Claude Code (card P13)

Source: <https://code.claude.com/docs/en/scheduled-tasks>, read on 24 December 2026.
Nothing else was looked at.

| Claude Code | OnlyBash |
| --- | --- |
| `/loop [interval] [prompt]`; `s`, `m`, `h`, `d`, also words at the end; seconds are rounded up to a minute | the same; the model reads the line |
| without an interval the model chooses a pause of 1 minute to 1 hour and says why, or ends the loop | the same: `reminder` with `next` or `stop` |
| without a prompt: a built-in one, or `.claude/loop.md`, then `~/.claude/loop.md`, cut at 25,000 bytes and read again for each turn | the same; the project's file counts only in a trusted repository |
| Esc while it waits ends a loop that sets its own pace; one with an interval is deleted by asking | the same; also `onlybash schedule rm ID` |
| tools `CronCreate`, `CronList`, `CronDelete` with cron lines, and `ScheduleWakeup` | one tool with seconds, times and days, on the scheduler of `/schedule` |
| 50 for each session; a repeating one ends after 30 days (7 before v2.1.330) | the same |
| they come only while the session is open and idle; a missed one is not made up for; they are back after `--resume` | the same |
| only skills that the model may start itself | the same |
| `CLAUDE_CODE_DISABLE_CRON=1` | the same, and `ONLYBASH_DISABLE_CRON=1` |
