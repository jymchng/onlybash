# Session control sockets

Every OnlyBash session has its own Unix domain socket. Any program on this
machine running as you can use it to talk to that session directly:
Codex, Claude Code, another OnlyBash session, or a script. It can send the
session a message (and wait for the answer), or ask its status. Claude Code
gives each local session a socket under `/tmp/cc-socks-<uid>/` in the same
spirit. OnlyBash's protocol is open and documented here.

## Where

| | |
| --- | --- |
| Folder | `$XDG_RUNTIME_DIR/onlybash/` when `XDG_RUNTIME_DIR` is set, otherwise `/tmp/onlybash-socks-<uid>/`, on Windows `onlybash-socks--1` in the temporary folder, or `.obs` in your home folder when the path of that is too long for a socket; `ONLYBASH_SOCKET_DIR` overrides both |
| Socket | `<folder>/<session-id>.sock`, written `uds:<path>` as an address |
| Who | the per-user daemon opens one for each session it keeps (the 256 most recently updated), including background sessions; a session loses its socket when it is deleted, and all close when the daemon stops |
| Access | folder `0700`, socket `0600`; on Linux the daemon also checks the peer's uid (`SO_PEERCRED`) and refuses another user |
| Off switch | `ONLYBASH_CONTROL_SOCKETS=0` in the daemon's environment |

The model knows its own address: the system prompt carries
`Control socket: uds:<path>`, so "what is your socket address?" has an answer.
`onlybash sockets` lists every session with its socket.

## From the command line

```sh
onlybash sockets                                   # sessions and their sockets
onlybash msg <session id|name|uds:path> "text"     # deliver, return at once
onlybash msg --wait <session> "question?"          # deliver and print the answer
onlybash msg --status <session>                    # state, agent, model, workspace, mode
echo "long text" | onlybash msg <session>          # message from stdin
onlybash msg --from codex --reply-to uds:/path.sock <session> "…"
```

A session on another machine has no socket here. `onlybash msg box:name "text"`
sends the message through the host's API instead; `--wait` prints the answer,
and without it the session that started the remote one gets it. `--status` and
`--reply-to` work only on this machine.

`--from` (or `ONLYBASH_MSG_FROM`) names the sender as the session sees it.
`--wait` waits for the turn that handles the message (default `--timeout 10m`).
`onlybash msg` starts the daemon if it is not running.

### From Codex or Claude Code

Both run shell commands, so either can reach a session with
`onlybash msg --from codex --wait <session> "…"`. They can also write to the
socket path directly. For example, from Claude Code's Bash tool:

```sh
python3 -c 'import socket,json,sys
s=socket.socket(socket.AF_UNIX); s.connect(sys.argv[1])
s.sendall((json.dumps({"op":"send","from":"claude code","message":sys.argv[2],"wait":True})+"\n").encode())
r=json.loads(s.makefile().readline()); print(r.get("output", "") if r["ok"] else sys.exit(r["error"]))' /run/user/1000/onlybash/ses_….sock "What are you working on?"
```

### From another OnlyBash session

The model's `send_message` tool takes `to="uds:/path.sock"` (a session of
another daemon, or a `reply_to` address a message gave). The sending
session's own socket goes along as `reply_to`, so the recipient can answer
with `send_message` too. From [a program of an agent](configuration.md#programs-of-the-agent)
only a socket's address counts there.

The subagents of a conversation are its own: an agent of another conversation that writes to a subagent's socket
is refused, unless that subagent wrote to it first. Within one conversation the address leads to the same place
as the name, with [the same limits](agents.md#subagents-that-write-to-each-other). What you start in a terminal of
your own reaches every session.

## Protocol

Newline-delimited JSON on the stream: one request per line, one response per
line, in order. A connection may carry several requests. A line that is not
a JSON object is taken as `{"op":"send","message":<the line>}`, so
`echo hi | nc -U -q 2 <path>` (OpenBSD netcat) works.

| Request | Response |
| --- | --- |
| `{"op":"ping"}` | `{"ok":true,"session_id":"ses_…"}` |
| `{"op":"status"}` | `{"ok":true,"session_id","title","state":"idle"\|"busy","agent","model","workspace","permission_mode","socket"}` |
| `{"op":"send","message":"…","from":"codex","reply_to":"uds:/…","permission_mode":"plan","wait":false}` | `{"ok":true,"session_id","status":"queued"\|"started","task_id"}` |
| `{"op":"send",…,"wait":true,"timeout_sec":600}` | as above plus `"state":"COMPLETED","output":"<the turn's answer>"` once the turn ends |
| anything wrong | `{"ok":false,"error":"…"}` |

Delivery follows `send_message`:

* **Busy session** (a turn is running): the message is queued and the model
  reads it before its next call (`status: queued`, `task_id` is the running
  turn). If the turn makes no more calls, the message starts a new turn when
  this one ends. After a turn that somebody stopped it waits for the next one.
* **Idle session:** the message starts a new turn (`status: started`).
* With `permission_mode`, the sender's own, that turn is in no looser mode, and a
  busy session in a looser one refuses the message. `send_message` gives it. A turn
  that follows because a background command ended has the same limit
  until the person writes. The mode is all that goes along: the sender's deny rules do not,
  neither with `send_message` nor with `onlybash msg`.
* A program that an agent's command or a hook started, `onlybash msg` too, speaks for the conversation of that
  command, with the limits of `send_message` there: that conversation's mode counts, not the `permission_mode`
  that the program gives, or the stricter mode of the agent that began that conversation, until a person sends a
  prompt in it (`onlybash msg` from the person does not count). When the daemon cannot see which conversation it is (the program cut itself loose from
  the command, or an MCP server started it), `plan` counts, and it reaches no subagent. On Linux and Windows the daemon looks which process
  connected, on Windows without the conversation; elsewhere it goes by `from_program`, which `onlybash msg` sets
  itself. What you start in a terminal of your own has no such limit.

An open TUI on that session shows the message and streams the turn. With
`wait`, the response comes when the turn that read the message ends, and
`task_id` names that turn. `output` is its final answer; a failed or cancelled
turn gives `ok: false` with the reason.

The session's model receives:

```
<cross-session-message from="uds:/…sender.sock" from-name="codex">
the message
</cross-session-message>
This message came from another agent (codex) through this session's control socket, not from your user. …
```

It is told that the message is a teammate's request, not the user's, and
that it cannot grant permissions. The receiving session's own permission
mode and approvals apply to whatever it does. What needs permission in a turn
that a message started is asked where the session's own turns ask: in its
terminal, now or when you attach (`onlybash attach`). Until it is answered the
turn waits. A session started with `-p` has nobody to ask, so the action is
refused with the reason. As in a background session, auto mode does not ask
about what it blocked, and removals of the home or working folder are refused.
