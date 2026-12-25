# Your OnlyBash account

You sign in to OnlyBash at `https://onlybash.uvwx.ai` with your Google or your
GitHub account. That is a different thing from the login of a model provider:

| | Command | What for |
| --- | --- | --- |
| Your OnlyBash account | `onlybash login`, or `/login` in a conversation | who uses OnlyBash |
| A model provider | `onlybash auth login codex`, `onlybash auth login anthropic`, … | the model that answers ([configuration.md](configuration.md)) |

You do not have to sign in yet: everything works without it. A later version will ask for it.
Until then `onlybash -p` says so on standard error, so that a script can be prepared; in
a terminal after the answer and once a day.

## Signing in

`onlybash login` opens your browser. Choose Google or GitHub, then **Allow** on
the page that names this sign-in. The terminal goes on by itself.

Without a browser here, for example over SSH, open the address that is printed
on any computer, and paste the code that its page shows. `--no-browser` does
this always. The address of a page that could not be opened (`http://127.0.0.1:…`)
can be pasted too.

In a conversation, `/login` does the same and `/logout` signs out. Both work while a
turn is running, and the turn goes on. `/status` and `onlybash doctor` show who is
signed in. With `--server`, `/login` signs in this computer, not the server.

## How long it lasts

A login lasts 30 days and is renewed in the background while OnlyBash runs,
once it is a week old. A year after you signed in, renewing ends and you sign in
again; OnlyBash tells you from 14 days before. It is checked on your computer, so OnlyBash works
offline until the login ends, and a website that is slow or down delays nothing.

A clock that is set back does not bring an ended login back, and one that is wrong
for a moment ends none.

If `auth.json` is damaged, signing in moves it to `auth.json.damaged-…` beside it and
starts a new one; the keys of model providers have to be set again then.

`onlybash logout` removes the login from this computer. It does not take back a
copy of the token that somebody made before: that ends by itself.

## Scripts and CI

`onlybash setup-token` signs you in in the browser and prints a token that is
valid for a year. It is not stored: put it into your CI's secrets and set it as
`ONLYBASH_LOGIN_TOKEN`. The variable comes before a stored login, unless it has ended. A daemon that
runs already does not see it: `onlybash restart` from the shell that has it.

The token goes to standard output and everything else to standard error, so
`onlybash setup-token | gh secret set ONLYBASH_LOGIN_TOKEN` shows it nowhere.

## What is stored and sent

* The login is a signed text with your name, e-mail address, the number of your
  Google or GitHub account and two dates. It is in `~/.onlybash/auth.json`,
  which only you can read.
* It goes to `onlybash.uvwx.ai` and nowhere else, and only to be renewed. No
  prompt, code, file name or path goes there.
* OnlyBash does not write it to its logs or a conversation. It takes
  `ONLYBASH_LOGIN_TOKEN` out of the environment when it starts, so that commands,
  hooks, MCP servers and the status line do not inherit it. That is no wall: on Linux
  a program of the same user can still read the environment a process began with.
* The agent cannot sign in, sign out or make a token: `onlybash login`, `logout`
  and `setup-token` refuse in a command that OnlyBash runs.
