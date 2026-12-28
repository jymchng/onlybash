# What a level of /code-review changes (card #457)

A real model without effort levels, `onlybash -p "/code-review LEVEL"`. Counted: how many of the planted bugs a review names.

| Change | no level | `low` | `high` |
| --- | --- | --- | --- |
| Seven bugs in one new part of a file and its caller (3 reviews each) | 7, 7, 7 | 6, 6, 7 | 6, 6, 7, and one finding that is not true |
| Six bugs, four of them in files that the diff does not show (8 reviews; `low` 5) | 35 of 48 | 22 of 30 | 43 of 48 |
| Requests for a review of the second change | 3 to 7 | 3 to 4 | 5 to 9 |

So `high` finds more where one has to read callers, and nothing more where all is in the diff. `low` is quicker, not
better at what it finds. One `high` review of the eight named three of the six bugs only. `xhigh` and `max` were not measured.

The screens show `/code-review high` on the second change, at 100 columns, and the same screen at 60.
