# Card #483, number 3: the same model at two providers has two lines in /usage

`walk.sh BIN part3.sh COLUMNS SHOTS` in a throwaway home: `hello` to provider `one`, then in `/model` the provider `two`, which has a model of the same
name, `hello again`, and `/usage`. The branch in `100` and `60` (columns); `before-100` is a build of dev without this change and without #703 and #709.
`api.py` answers for both and reports 12,000 tokens each time. No request went to a real model.

| "By model" | |
| --- | --- |
| Before | `standin-1` 24.0k tokens |
| After | `standin-1 · one` 12.0k tokens, `standin-1 · two` 12.0k tokens |
