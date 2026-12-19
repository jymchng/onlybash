# Wave 1 (local sessions) — live run, 2026-12-19

These captures come from the real binary, built from `feat/spawn-sessions-wave1`. It ran in tmux (120×40) against an isolated `ONLYBASH_HOME` (its own daemon) with a project folder containing `demo/`.

| File | What it shows | Model |
| --- | --- | --- |
| `01-spawn-notice.txt`, `02-expanded.txt` | A run calls `spawn_session` and the spawned session writes `demo/hello.txt`. While the spawner's `bash sleep 12` runs, `● Session "demo" finished: completed` / `⎿ done` appears in its transcript, and the model reads the notice at the next tool boundary. The `Session` row is missing its preview here; the fix came after this capture. | Scripted OpenAI-compatible stub (the ChatGPT account was rate-limited) |
| `03-real-model-first-run-reply-loop.txt` | The first real-model run. The notice ended in "Reply with send_message…", and the model messaged the session, which ran another turn and sent another notice. The notice was reworded to "This is a status update; no reply is needed" as a result. | gpt-6-luna through the owner's OpenAI-compatible gateway |
| `04-real-model-spawn-notice.txt`, `05-real-model-expanded.txt` | After the rewording: `● Session(demo · demo)` → `Started "demo" (ses_…) · onlybash attach demo`, `● SessionStatus(list)` → `1 session`, then the notice, and the model reports the session finished with no reply loop. `demo/hello.txt` contains `hi`, written by the spawned session. | gpt-6-luna |
| `06-hub-spawned-marker.txt` | `onlybash agents`: each spawned row reads `demo  ↳ spawned · <prompt>`. | — |
| `07-session-list-spawned-by.txt` | `onlybash session list --spawned-by <spawner>` with the `SPAWNED BY` column. | — |

The gateway refuses `max_completion_tokens`, `temperature` and `reasoning_effort`, so a local relay dropped those three fields and forwarded everything else unchanged. The key was passed with `--key-env` and is not in any file here. The other hub rows are older sessions in that throwaway home.
