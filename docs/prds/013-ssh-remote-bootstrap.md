# PRD-013: Remote hosts over SSH — start the daemon there, tunnel the API

Status: implemented (v0.8.117) · Wave 3 · Depends on: 011 · Enables: 012 on machines with only SSH access

## Problem

PRD-011 reaches a remote server by URL, which means the person must run
`onlybash server` there, expose a port, set up TLS and hand out a token.
Most remote machines a developer uses (a build box, a GPU host, a dev VM)
are reachable by SSH and nothing else. The per-user daemon
(`internal/daemon`) already solves "start a server on demand, on a random
loopback port, protected by a control key" locally; it has no remote form.

## Goal

`remoteHosts.gpu = {"ssh": "me@gpu-01"}` is enough: the first use connects
over SSH, makes sure a compatible `onlybash` is installed there, starts (or
finds) the person's daemon on that host, and tunnels its loopback API back
to the local daemon. No port is opened on the remote host and no token is
typed.

## Design

1. **Transport: the system `ssh` binary**, not a Go SSH library (no new
   dependency; the person's `~/.ssh/config`, agent, jump hosts, keys and
   known-hosts policy apply unchanged). Every invocation passes
   `-o BatchMode=yes` (never prompts; a host that needs a password fails
   with a clear message) and `-o ControlMaster=auto -o ControlPersist=10m
   -o ControlPath=~/.onlybash/ssh/%C` so the bootstrap commands and the
   tunnel share one connection.
2. **Bootstrap** (`internal/remote/ssh.go`), on first use and when the
   handshake fails:
   1. `ssh host onlybash version --json` (`--json` is new: `{version,
      api_version}`; `onlybash version` exists) → if missing, or older than the
      supported `api_version`, and `remoteHosts.gpu.install` is true
      (default false), run the official installer remotely
      (`curl -fsSL https://onlybash.uvwx.ai/install.sh | sh` with
      `ONLYBASH_VERSION` pinned to the local version); otherwise fail with
      the command the person should run.
   2. `ssh host onlybash daemon ensure --json` (new subcommand: start the
      per-user daemon if needed, exactly as any local client does through
      `daemon.Manager`, and print `{url, version, control_key_path}`; the
      key itself is never printed).
   3. Open the tunnel: `ssh -N -L <local socket>:127.0.0.1:<remote port>
      host`, forwarding a **Unix socket** on the local side
      (`~/.onlybash/ssh/<host>.sock`, 0600) so no local TCP port is
      exposed to other users.
   4. Authenticate: the remote control key is read over the same SSH
      connection (`ssh host onlybash daemon key`, printed only to the SSH
      channel, kept in memory by the local daemon, never written locally).
3. **Lifecycle.** The local daemon owns the tunnel process (one per host),
   restarts it when the handshake fails, and closes it when the host has no
   mirrored session left and has been idle for `ONLYBASH_REMOTE_IDLE_MS`
   (default 15 min). The remote daemon's own idle exit
   (`internal/daemon`) does not stop sessions that are running; while
   mirrored sessions exist, the follower (012) keeps the remote daemon
   active through its event stream.
4. **Client over a Unix socket.** `internal/client` gains a constructor that
   dials a Unix socket (`http.Transport.DialContext`), used for SSH hosts.
5. **Diagnostics.** `onlybash remote test gpu` prints each step (ssh
   reachable, binary version, daemon url, tunnel up, handshake) with the
   failing command's stderr on error.

## Public surface

* Settings `remoteHosts.{name}.ssh`, `.install` (bool), `.sshOptions`
  (extra `-o` options; `ProxyCommand` and `LocalCommand` are refused so
  project settings cannot run commands, and hosts are user-scope only
  anyway, 011).
* CLI `onlybash version --json`, and a new `onlybash daemon` command group:
  `onlybash daemon ensure --json`, `onlybash daemon key` (prints the
  control key only when stdout is not a terminal; for SSH use).
* `ONLYBASH_REMOTE_IDLE_MS`.
* `docs/configuration.md`, `docs/OPERATIONS.md` ("Remote hosts over SSH").

## Compatibility and parity

Claude Code's remote options are cloud environments and Remote Control.
OnlyBash keeps to the person's own machines; SSH is how they already reach
them. A host configured with `url` (011) is unaffected.

## Risks

* **Installing software remotely** is opt-in per host (`install: true`) and
  pins the version and checksums (the installer verifies
  `checksums.txt`).
* **Control key exposure:** carried only on the SSH channel and in memory;
  never logged, written locally, put in a transcript or a tool result.
* **ControlMaster sockets** live in a 0700 directory.
* **Platform:** Unix sockets for forwarding need OpenSSH ≥ 6.7 on the
  client. Windows' ssh lacks them and ControlMaster, so SSH hosts are
  refused there with that reason; a host with a `url` works.

## Tests

* An `ssh` stub on `PATH` (a script that records its arguments and runs
  the remote command locally against a temp home, and for `-L` proxies a
  socket to a second in-process server) drives:
  `TestSSHBootstrapStartsRemoteDaemon`, `TestSSHBootstrapRefusesOldVersion`,
  `TestSSHInstallOnlyWhenAllowed`, `TestSSHTunnelRestartsAfterDrop`,
  `TestSSHNeverPassesProxyCommand`, `TestControlKeyNeverWritten`.
* `TestClientOverUnixSocket` in `internal/client`.

## Acceptance

`remoteHosts.lab = {"ssh": "localhost"}` (sshd on the test machine, a second
OnlyBash home for the remote side): `onlybash remote test lab` shows every
step `ok`; a spawned session on `lab` completes and notifies (012); after
the idle period the tunnel process is gone. Evidence saved.

## Implementation notes (v0.8.117)

* The tunnel uses its own SSH connection (`ControlMaster=no`), not the
  shared master, so killing the tunnel process ends the forward; bootstrap
  commands share the master. Both end on idle close and daemon stop.
* `binary` (not in the original design) names onlybash on the host when it
  is neither on `PATH` nor in `~/.local/bin` (non-interactive SSH shells
  often lack `~/.local/bin` on `PATH`).
* When the ControlMaster socket path would be too long for ssh, it goes to
  `$TMPDIR/ob-ssh-<uid>/` (0700).
* `ssh` tests use `internal/remote/sshtest`, a shell-script stub that runs
  remote commands in a fake home and serves `-L` from the test binary.
* The two fixes found in the live run (the master outliving the daemon
  after an idle close, and the "too old" wording) were re-run live on
  2026-12-20 against the same SSH-only host
  ([evidence](../../evidence/remote-sessions-wave3/05-live-rerun-of-fixes.txt)).
