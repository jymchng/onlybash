# Signing in to an OnlyBash account

The built program in tmux at 100 and 60 columns, against the real code of the
website's sign-in on this computer (so the address is `http://localhost:8787`,
not `https://onlybash.uvwx.ai`). Google and GitHub are stand-ins, the key is for
tests only and the person is made up. `xdg-open` is a script that does what a
person does in the browser: choose GitHub, press Allow.

- 01: `/login` while the website has no provider set up: no browser opens.
- 02, 03: the browser opens and brings the sign-in with GitHub.
- 04: `/status` names the account.
- 05: `/logout`. Before it, the daemon was started again with a login that was
  eight days old, and renewed it.
- 06, 07: `/login` without a browser, with the code that the page shows, by Google.
- 08: `onlybash login` with a code. 09: `onlybash setup-token > FILE`.
- 10, 11: the command menu and `onlybash doctor`, with a simpler stand-in website.

The home folder of the run was searched for the token of 09: it is nowhere.
