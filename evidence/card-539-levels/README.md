# `/effort`: every level, and one of your own

The real binary in tmux with a stand-in for the model, at 100 and 60 columns. `before-*` is v0.8.216, `after-*`
this branch. `.ansi` has the colours.

* `*-max-*`, `*-levels-*`: the model takes everything. Typed: `/effort max`, `hello one`, `/effort minimal`,
  `/effort hihg`, `/effort status`, `hello two`. `*-slider-*`: `/effort` alone; its look changes in the next
  pull request.
* `after-max-refused-*`, `*-refused-*`: the provider takes `low`, `medium` and `high` and answers HTTP 400 to
  the rest, as OpenAI does. Typed: `/effort max`, `hello one`, `hello two`, `/effort turbo`, `hello three`.
* `after-field-refused-100`: the provider does not know the field. Typed: `/effort high`, `hello one`, `hello two`.
* `after-limit-*`: `"maxEffortLevel": "medium"` in the settings. Typed: `hello one`, `/effort turbo`,
  `/effort status`, `hello two`.
* `sent.txt`: the level in each request of these runs, as the stand-in got it (`-`: none).
* `every-way.txt`: the same for `-p`, with the level named by the flag, the variable, a skill, `--settings`,
  the user's settings and a repository's, without a limit and with two.
