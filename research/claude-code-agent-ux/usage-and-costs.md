# Claude Code: /usage and what it keeps

Read on 2026-12-23 from <https://code.claude.com/docs/en/costs.md>, `commands.md`, `sessions.md` and
`claude-directory.md`. Not tried in the program.

- `/cost` and `/stats` are aliases of `/usage`; `/stats` opens on the Stats tab.
- The Session block:

  ```text
  Estimated cost:        $0.55
  Total duration (API):  6m 20s
  Total duration (wall): 6h 33m 10s
  Total code changes:    0 lines added, 0 lines removed
  Usage by model:
     claude-sonnet-4-6:  1.2k input, 5.3k output, 940.0k cache read, 50.0k cache write ($0.55)
  ```

- Costs are computed locally from token counts at list price, or at the managed `modelPricing`.
- On a subscription: plan limits, and usage by skill, subagent, plugin and MCP server. `d` is the last 24
  hours, `w` the last 7 days, computed from the session history on this machine.
- Nothing shows spending per project.
- `~/.claude/stats-cache.json` holds the "aggregated token and cost counts shown by `/usage`". It is listed
  under "Kept until you delete them": the cleanup that removes transcripts after `cleanupPeriodDays` leaves
  it, and `claude purge` does not list it. Deleting it loses the "historical totals shown by `/usage`".
