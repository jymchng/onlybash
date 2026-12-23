# Claude Code on a company network

Read 2026-12-23 from https://code.claude.com/docs/en/network-config and the
public changelog. No product code was read.

| Topic | Claude Code says | OnlyBash |
| --- | --- | --- |
| Proxy variables | "respects standard proxy environment variables"; lower case works; "uses the first one that's set in the order `https_proxy`, `HTTPS_PROXY`, `http_proxy`, `HTTP_PROXY`" | the same order for `https://`; `http://` uses `HTTP_PROXY` only, as git and curl do |
| `NO_PROXY` | "space-separated format" or "comma-separated format"; `*` for all | the same, and address ranges |
| SOCKS | "does not support SOCKS proxies" | works |
| Unusable proxy address | "stops launch with an error naming the variable to fix" | starts with a warning; each request says it, without the value |
| Authorities | trusts its own list and the system's store; `NODE_EXTRA_CA_CERTS` adds to them; a file it cannot read is ignored with a warning | the system's store and `NODE_EXTRA_CA_CERTS`; the same warning |
| Client certificate | `CLAUDE_CODE_CLIENT_CERT`, `CLAUDE_CODE_CLIENT_KEY`, `CLAUDE_CODE_CLIENT_KEY_PASSPHRASE`; replaced files count without a restart | these names and `ONLYBASH_CLIENT_*`; the same |
| Background process | "inherits the environment of whichever shell starts it first"; put the variables in the `env` block of the settings | the same, and it says when a terminal's variables differ |
| Untrusted certificate | fails at once with the hint, no retries (changelog) | the same |
| Checking switched off | `NODE_TLS_REJECT_UNAUTHORIZED` | not read, on purpose |
| What is used | `/status` | `onlybash doctor` |
