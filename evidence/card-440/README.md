# Card #440: the features of v0.8.192 and v0.8.193 with a real model

The real binary in tmux, 100 columns, asked in plain words, model gpt-6-luna (`luna-mini` is a second name
for it that stands for the cheap model). `.txt` as read, `.ansi` with colours. "Release" is v0.8.193;
"repaired" is dev with the repairs of this card and calls itself v0.1.0-dev.

1. and 2. An answer with headings, a nested list, a table of five columns and code (release).
3. "Have a cheap model look through logs/web.log": `/tasks` names the model of each subagent (release).
   The answer is right, but the model started the subagent twice.
4. A subagent is started in plain words and stopped (repaired; the release started a session instead).
5. A session is stopped, and its background command with it (repaired).
6. A note is found and changed from a second worktree (release; one call failed, repaired since).
7. A `/fork` copy corrected a file in a worktree of its own (release).
8. A long MCP result: checker and total, which stand at its end, are right (repaired). The third answer is
   wrong: one order was lost in transit. The model searched for words of its own choice; so did 3 of 4 runs, and
   the fourth found the state but made up the order's number.
9. An agent's own MCP server waits for approval: the person is told (repaired; the release did not say so in two tries).
10. Approved, the agent answers (repaired).
11. Two skills in one line, then `/skill-doctor` (repaired).
