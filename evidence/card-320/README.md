# Cards #320 and #321: a provider added while the daemon runs, and a gateway that refuses the effort

Real binary in tmux with a temporary home folder and two small stand-in gateways
("one" and "two", `api` `anthropic`, no key) that answer HTTP 400 `Unsupported
parameters: output_config` to a request with an effort. Files end in `.txt` (plain)
and `.ansi` (colours: `cat` it). 100 columns, or 60 where the name says so. Before:
commit fa8a37b0. After: this branch.

| Files | Typed | Before | After |
|---|---|---|---|
| 01, 02 | `onlybash restart`, the provider copied into settings.json, `onlybash -p hi` | "not defined … save them", though it is saved | the gateway answers |
| 03, 04 | `config set notifySpawner turn`, `config set daemonIdleMinutes 30` | "restart" for both | "restart" for the second only |
| 05, 06, 15 | `remote test box`, a host without a provider, then (15) with one | nothing about it | what is missing and how to set it up; "provider: gw, ready" |
| 07, 08 | `hi`, settings.json changed to gateway two under the open session, `hi again` | gateway one answers still | gateway two answers |
| 09, 10; 11, 12 (60, after a resize) | `onlybash --effort low`, `hi`, `hi again` | both fail with HTTP 400 | both are answered, one notice |
| 13, 14 | `config set providers.gw.reasoning.efforts '[]'`, `-p --effort low hi`; the gateway's log | the effort is sent and refused | no effort is sent |
