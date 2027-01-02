# A skill with `context: fork` (card #541)

gpt-6-luna over a ChatGPT login, in the window, 1 January 2027, throwaway home. The skill `risk-view` asks for an
answer of three lines; the last is `Filed under: RV-294`. Read from the transcripts:

| | Before (dev at e3853afe7) | After |
| --- | --- | --- |
| Agents started for one use | 3, one inside the other, until the depth limit refused the fourth | 1 in each of 5 uses |
| The conversation ran the skill again when its answer arrived | 2 of 3 (measured with the first repair only) | 0 of 5 |
| The person got the three lines | 2 of 4 | 5 of 5 |

Three uses were typed (`/risk-view We move all servers in one night`, …), two chosen by the model ("What is the
largest risk of this plan, in our format: …").

- `01-forked-skill-100`: the last two uses, 100 columns
- `02-the-same-at-60`: the same window at 60 columns
