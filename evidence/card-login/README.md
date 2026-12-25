# Signing in to an OnlyBash account

The built program in tmux at 100 and 60 columns, with a stand-in for the
website on this computer (so the address is `http://127.0.0.1:8791`, not
`https://onlybash.uvwx.ai`), a key that is for tests only, and a made-up
person. `xdg-open` is a stand-in too, which opens the page after four seconds.

- 01: `/login` in the menu.
- 02: the panel: the browser opens; the address and a line for a code are there.
- 03: the browser brought the sign-in.
- 04: `/status` names the account.
- 05: `/logout`.
- 06: `onlybash login` without a browser: a wrong code, then the one of the page.
- 07: `onlybash doctor`.
- 08: `onlybash setup-token > FILE`: the token goes only to the file.

Afterwards the whole home folder of the run was searched for both tokens: the
login is in `auth.json` and nowhere else, the one for automation nowhere.
