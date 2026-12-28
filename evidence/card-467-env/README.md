# Card #467, second part: `env` of the settings wins over the shell

The program in tmux at 100 and 60 columns with a stand-in model on this machine. The shell has
`APP_MODE=shell APP_LOCAL=shell DISABLE_TELEMETRY=0 HTTPS_PROXY=http://127.0.0.1:1`. The person's own
settings set `APP_MODE` to `mine`, the project's `settings.local.json` (trusted) `APP_LOCAL` to
`project`, the managed file `DISABLE_TELEMETRY` to `1` and `HTTPS_PROXY` to port 9.

| Files | What was typed | What they show |
| --- | --- | --- |
| `env-01` | `! echo $APP_MODE $APP_LOCAL $DISABLE_TELEMETRY $HTTPS_PROXY` | the values of the settings |
| `env-02` | `/cd` to another folder, `! echo $APP_MODE $APP_LOCAL` | `APP_LOCAL` has the shell's value again; the person's own setting stays |
| `env-03` | `onlybash config check` in the project | the four variables and the file that counts, without the values |
