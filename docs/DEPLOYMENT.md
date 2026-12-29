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
  they have to fit into the database's `max_connections`.
* Give each machine a stable `ONLYBASH_MACHINE_ID`.
* Point every node at the same NATS cluster and the same PostgreSQL database.
* Give all of them the same `ONLYBASH_FABRIC_KEYS`. Without keys a server on NATS does
  not act on its inbox ([how](OPERATIONS.md#cluster-fabric-keys)).
* Sessions heartbeat, so crashed machines drop out of the registry after one
  lease TTL.

## Hardening checklist

1. Set `ONLYBASH_API_TOKEN` and terminate TLS in front of the server.
2. Use `ONLYBASH_EXECUTOR=docker` for untrusted tasks; leave `ONLYBASH_SANDBOX_NETWORK`
   off unless the task needs the network.
3. Set per-agent budgets (`max_runtime`, `max_budget`, `max_tokens`,
   `max_turns`).
4. Keep `ONLYBASH_DATA_DIR` on a volume you back up; it holds transcripts and
   workspaces.
5. Ship logs to a collector: the server emits structured JSON.
