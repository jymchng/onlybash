# PRD-011: Remote hosts — naming, reaching and trusting other OnlyBash servers

Status: implemented (v0.8.116) · Wave 2 · Depends on: — · Enables: 012, 013, 015

## Problem

An OnlyBash server can run anywhere (`onlybash server`,
`deploy/docker-compose.yml`; `ONLYBASH_API_ADDR`, `ONLYBASH_API_TOKEN`,
Postgres, NATS), and every client command takes `--server URL --token T`
(`cmd/onlybash/cli_helpers.go:40`). But a **run** has no way to name such a
server: settings list model providers, not OnlyBash hosts; the daemon never
holds a client for another server; nothing checks that a remote server
speaks a compatible API before work is handed to it. Without a named,
verified host, a tool cannot spawn a remote session (012).

## Goal

The person declares remote OnlyBash hosts once; the daemon keeps a verified
client per host; runs and the CLI refer to a host by name. Credentials never
enter a transcript, a prompt or a tool result.

## Design

1. **Settings** (`settings.json`, user scope; project scope may *reference*
   but not *define* hosts, so a cloned repository cannot point the person's
   agent at an attacker's server):

   ```json
   {
     "remoteHosts": {
       "build-box": {
         "url": "https://build-box.internal:8443",
         "tokenEnv": "BUILD_BOX_ONLYBASH_TOKEN",
         "tokenHelper": "op read op://infra/build-box/token",
         "caFile": "~/.onlybash/ca/build-box.pem",
         "defaultProjectDir": "/srv/work",
         "allowSpawn": true,
         "maxSessions": 4,
         "description": "16-core Linux builder"
       },
       "gpu": { "ssh": "me@gpu-01", "allowSpawn": true }
     }
   }
   ```

   `url` (HTTP API) or `ssh` (PRD-013) is required. Tokens come from
   `token` (discouraged), `tokenEnv`, `tokenHelper` (cached like
   `apiKeyHelper`, `ONLYBASH_API_KEY_HELPER_TTL_MS`) or `auth.json`
   (`onlybash remote login build-box`). Plain `http://` is refused except
   for loopback and SSH tunnels.
2. **Host registry** (`internal/remote`, new package): `Hosts` loads
   settings, builds one `*client.Client` per host lazily (custom
   `http.Client` with the CA bundle and `requestTimeout`), and caches the
   handshake. Injected into the server; no globals.
3. **Handshake.** `GET /v1/runtime/info` gains `api_version` (integer,
   starts at 1), `machine_id`, `capabilities`
   (`["sessions","spawn","events.stream","messages","notices"]`) and
   `version`. A host is **usable** when it answers with `api_version` in the
   supported range and lists `sessions` and `events.stream`. The result is
   cached for 60 s; failures are reported with the reason (`unreachable`,
   `unauthorized`, `incompatible api_version 0`, `TLS: unknown authority`).
4. **Who may see hosts.** The model sees host **names, descriptions and
   status** only (`spawn_session` lists them when `host` is invalid;
   `session_status action=hosts`). URLs and tokens stay in the daemon.
5. **CLI.** `onlybash remote list` (name, url/ssh, status, version,
   machine), `onlybash remote test <name>`, `onlybash remote login <name>`
   (stores the token in `auth.json`, 0600), `onlybash remote add <name>
   --url …` (writes user settings). `--server` keeps working for one-off
   commands.
6. **API for clients.** `GET /v1/remote/hosts` returns the same listing as
   the CLI (no secrets), so the TUI and hub can show hosts (015).

## Public surface

* Settings `remoteHosts.{name}.{url|ssh, token, tokenEnv, tokenHelper,
  caFile, defaultProjectDir, allowSpawn, maxSessions, description}`.
* `GET /v1/runtime/info`: `api_version`, `machine_id`, `capabilities`.
* `GET /v1/remote/hosts`; `onlybash remote list|test|login|add`.
* `docs/configuration.md` ("Remote hosts"), `docs/api.md`,
  `docs/env-vars.md` (token variables).

## Compatibility and parity

Claude Code reaches cloud environments it manages (`--cloud`,
`--environment ccpool_…`) and other machines through Remote Control. OnlyBash
has no cloud; a remote host is the person's own OnlyBash server, which is the
equivalent of a self-hosted environment. Existing `--server` use is
unchanged.

## Risks

* **Credential leakage** into transcripts or logs: tokens are resolved in
  `internal/remote` only; `slog` attributes redact `Authorization`;
  a test asserts no token appears in tool results or events.
* **Project settings hijack:** hosts are definable only in user settings
  (enforced in `internal/config` merge).
* **Version skew:** the handshake refuses incompatible servers before any
  spawn.

## Tests

* `TestRemoteHostsFromUserSettingsOnly`, `TestRemoteHostTokenSources`.
* `TestHandshakeAcceptsCompatibleServer` and refusal cases (two
  `httptest` servers: one current, one with `api_version` 0; one with a bad
  token; one with an unknown CA).
* `TestRemoteListHidesSecrets` (API and CLI output).
* `TestRuntimeInfoReportsCapabilities`.

## Acceptance

With `remoteHosts.build-box` pointing at a second local server on another
port with its own token, `onlybash remote list` shows it `ready` with its
version and machine id; a wrong token shows `unauthorized`; nothing prints
the token.
