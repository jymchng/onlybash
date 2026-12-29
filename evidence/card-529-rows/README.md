# Card #529: the rows left of the parity table

Made with the scripts of `evidence/card-529/scripts` (`limit`, `summary`), at 100 and 60 columns, against a stand-in model.
Before this card neither menu existed.

- `limit-…`: a rate limit of an hour stops the turn. 1 the wait, 2 cancelled with Esc, 3 `/rate-limit-options`, 4 the wait
  started again there, 5 the menu during the wait.
- `summary-…`: a conversation of 250,000 tokens, its times set back by 30 hours while no daemon ran. 1 the menu after
  `--continue`; at 60 columns 2 is Esc, and all of it stays; at 100 columns 2 is the summary, and 3 is the next
  `--continue`, where nothing is asked again.
