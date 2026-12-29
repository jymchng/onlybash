# customHeadersHelper (card #518)

`run.txt`: the built program with a stand-in model that notes the header `X-Gate` it was sent. Two turns
need one run of the command. One that fails does not fail the turn; the daemon's log says why. (That the
script without a first line `#!` failed in this run was changed afterwards: only a path with blanks
is started directly, anything else by the shell.)

Nothing here was tried against a real gateway. The refusal with 401, the second try, tokens that end and
redirects are in `internal/config/headers_helper_test.go`.
