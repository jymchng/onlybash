# Costs and budgets in Claude Code's public documentation

Read on 2026-12-28 for card #470: `code.claude.com/docs/en/costs`, `commands`,
`cli-reference`, `headless`, `agent-sdk/cost-tracking` and the changelog.

* `/usage` (aliases `/cost`, `/stats`) shows the session: estimated cost, API and wall
  duration, lines changed, tokens per model, and since 2.1.251 a line on the prompt cache.
* On a subscription it also shows plan limits, shares per skill, subagent, plugin and MCP
  server, recommendations and loops. `d` and `w` switch between 24 hours and 7 days, "computed
  from local session history on this machine". No dollar figures per project or conversation.
* The dollar figure is an estimate at list price, or at the rates of `modelPricing`.
* `--max-budget-usd` (print mode): the run stops once the estimate reaches the amount. Spend
  of subagents counts. What was restored with `--continue` or `--resume` does not. At the cap
  a new subagent fails with `Budget limit reached` and background subagents are stopped
  (2.1.217). The result has the subtype `error_max_budget_usd`; `total_cost_usd` includes the
  reply that crossed the cap.
* There is no setting for a budget per conversation, and no warning before the cap is
  described. OnlyBash has both.
