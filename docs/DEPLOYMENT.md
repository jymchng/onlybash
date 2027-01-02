# Deployment

## Single binary

```sh
go build -o onlybash ./cmd/onlybash
ONLYBASH_API_TOKEN="$TOKEN" ONLYBASH_API_ADDR=:8080 ./onlybash server
```

The server needs no external services in its default configuration: the
in-memory store and in-process fabric are enough for one machine. That store is
empty after a restart: set `ONLYBASH_DB_URL` to keep agents, sessions and tasks.

Without `ONLYBASH_API_TOKEN` anybody who reaches the port can run commands. On your
own machine listen on `127.0.0.1:8080`; anywhere else set a token.

This is the shared server. `onlybash` on a person's own computer needs none of it: it
starts a daemon for that person by itself.

## Container

```sh
docker build -f deploy/Dockerfile -t onlybash:dev .
docker run --rm -p 127.0.0.1:8080:8080 -v onlybash-data:/data \
  -e ONLYBASH_API_TOKEN="$TOKEN" -e ONLYBASH_API_KEY="$ANTHROPIC_API_KEY" onlybash:dev
```

The image is Alpine with `bash` and `git`, and runs as an unprivileged user (65532);
a folder of the host in place of the volume must belong to that user. The agent's
commands run inside the container. What your projects need beyond that, such as a
compiler, goes into the `apk add` line of `deploy/Dockerfile`. The `docker` executor
needs a Docker client and socket in the container; without them keep `local`, and
constrain the network at the container level.

## Full stack with NATS and PostgreSQL

```sh
cd deploy && docker compose up --build
```

This starts NATS JetStream, PostgreSQL and OnlyBash wired together. Set
`ONLYBASH_PROVIDER`, `ONLYBASH_MODEL` and `ONLYBASH_API_KEY` in the environment (or a `.env`
file next to the compose file). It is an example for one machine: it publishes the
ports of all three, with a fixed database password and without an API token.

## Scaling out

* Use `ONLYBASH_TRANSPORT=nats` so sessions on different machines share one fabric.
* Use `ONLYBASH_DB_URL` so the registry and tasks are durable across restarts.
  Each server opens up to 16 connections (`ONLYBASH_DB_CONNECTIONS`); together
  they have to fit into the database's `max_connections`. From 8 on, two are kept
  for storing events and two for stops and leases, so that load does not hold
  these up. See [how much one server carries](#how-much-one-server-carries).
* Give each machine a stable `ONLYBASH_MACHINE_ID`.
* Point every node at the same NATS cluster and the same PostgreSQL database.
* Give all of them the same `ONLYBASH_FABRIC_KEYS`. Without keys a server on NATS does
  not act on its inbox ([how](OPERATIONS.md#cluster-fabric-keys)).
* Sessions heartbeat, so crashed machines drop out of the registry after one
  lease TTL.

## Limits for commands

300 turns that run a command in the same moment need up to 4,000 open files, and about 850
processes in the sandbox when each command is a short pipe; what your commands start comes on top. The daemon
logs at its start when it may have fewer than 4,096 of either.

* On Linux, where a limit on processes is below 16,000 (`ulimit -u`, or the pids limit of the
  container or service), the daemon takes its threads at the start and runs only as many commands at once as
  they suffice for: 41 with a limit of 1,000. The others wait. So a build with many processes makes
  other commands wait or fail, but does not end the daemon. A command that is
  let in may use all but an eighth of the limit (all but 256 from a limit of 2,048 up); beyond that its shell
  says "Cannot fork".
* A command that finds no process or open file waits for up to 30 seconds. Then the model is told that nothing
  was run, which limit it was, and to try again.
* Of each command the newest 1 MB of output stays in memory while it runs. Longer output is kept in a file, up
  to 64 MB (`ONLYBASH_TOOL_OUTPUT_SPILL_MAX`), until the conversation is deleted. The file ends early, and says
  so, when the disk has less than 512 MB free.
* With 300 commands that print 5 MB each the daemon used up to 0.85 GB of memory, and 1.5 GB of disk.

## How much one server carries

Measured on 4 processors that the server, PostgreSQL 16 and the test itself shared,
with a stand-in for the model that streams each answer for 2 s, and turns that run
no commands (your commands and builds need processors of their own):

| Conversations at once | Turns finished per second | Until the model is asked, 50 / 95 of 100 turns |
|---|---|---|
| 100 | 42 | 0.15 s / 0.5 s |
| 300 | 87 | 0.6 s / 2 s |
| 1,000, all prompts in the same moment | 75 | 6 s / 14 s |
| 300, the database 20 ms away | 24 | 6 s / 10 s |
| 300, the database 20 ms away, 48 connections | 59 | 1.4 s / 3.8 s |

* With a database near the server the processors are the limit, about 75 to 90
  turns per second. Leave `ONLYBASH_DB_CONNECTIONS` at 16: more did not help.
* A turn asks the database about 25 times. When it is in another zone or region,
  raise `ONLYBASH_DB_CONNECTIONS` to 48 and PostgreSQL's `max_connections` with it.
* The server used about 0.5 GB of memory with 1,000 conversations, and 0.3 GB with 300.
* When the database is away (a restart, a failover), turns that run wait for it, however
  long it takes, and then go on; nothing is stored twice. New requests get an error
  meanwhile.
* When one server stops or loses its way to the database for 5 minutes, another one on the
  database (or the same one, started again) ends its turns as failed and says why. A new
  message goes on with the conversation. A server that comes back later stops such a turn
  and stores nothing more of it. With only one server, a turn whose server died ends 5
  minutes after it is started again.
* When a copy of the database takes over that lacks the last seconds, each server writes
  again what it wrote in the last minute (up to 32 MB) and the copy lacks, before it does
  anything else, and logs how many writes that were. What a server wrote that stopped at the
  same time is lost, and a conversation deleted in that minute through another server may come
  back. Where that matters, use synchronous replication (`synchronous_standby_names`):
  then the copy lacks nothing.

## Hardening checklist

1. Set `ONLYBASH_API_TOKEN` and terminate TLS in front of the server.
2. Use `ONLYBASH_EXECUTOR=docker` for untrusted tasks; leave `ONLYBASH_SANDBOX_NETWORK`
   off unless the task needs the network.
3. Set per-agent budgets (`max_runtime`, `max_budget`, `max_tokens`,
   `max_turns`).
4. Keep `ONLYBASH_DATA_DIR` on a volume you back up; it holds transcripts and
   workspaces.
5. Ship logs to a collector: the server emits structured JSON.
