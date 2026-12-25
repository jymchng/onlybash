# Card P39: /code-review follows REVIEW.md, a stack, choices that stay

The real binary in tmux at 100 and 60 columns. The repository in `/var/tmp/demo` has `REVIEW.md` and `api/REVIEW.md` on `origin/main` and
two branches on one another. A stand-in answers for the model: what a review finds is not shown here.

| File | Typed | What to see |
| --- | --- | --- |
| 01 | `/code-review high --max-findings 5` | the REVIEW.md files that count, and their branch |
| 02 | `/code-review --stack` | both branches; the level and limit typed last |
| 03 | `/code-review default --max-findings default` | no longer reused |
