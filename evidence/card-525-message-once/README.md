# Card #525: a message repeated across a restart counts once

`bench.sh once.sh` with the real daemon and the stand-in model `st.py`. A
message goes to a running turn, the turn ends, and the same message id is sent
again, before and after `onlybash daemon stop` and a new start:

```
to the running turn: {"id":"msg_1","status":"queued"} 202
"state":"COMPLETED"
again: {"id":"msg_1","status":"queued"} 202
✓ daemon stopped
daemon restarted
again after a restart: {"id":"msg_1","status":"queued"} 202
another one: {"error":{"code":"conflict","message":"no turn is running in this session; submit the message as a task"}} 409
```

Before, the third answer was the 409 of the last line, and the sender then
started a turn with the same text. An `onlybash server` without a database keeps
no conversations over a restart, so there is nothing to recognize there.
