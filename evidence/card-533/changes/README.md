# The changes of a turn that still runs (card #533)

* `before/` (v0.8.221) and `after/`: `/diff` in the terminal at 100 and 60 columns while the first turn runs
  `echo hello > made; sleep 75`, with a stand-in for the model. `cat` the `.ansi` files for the colours.
* `behind-*.png`: the page when the files of the turn that runs could not be looked at in time (`TestChangesPage`, stand-in server).
* With the real program: `TestChangesOfTheFirstTurnWhileItRuns` (`internal/web`), `TestPatchWhileATurnRuns`
  (`internal/snapshot`) and `TestBrowserUI` (`test/e2e`).
