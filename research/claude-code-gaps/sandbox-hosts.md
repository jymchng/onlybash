# Hosts that sandboxed commands may connect to

From Claude Code's public documentation (`sandbox-reference`, `sandbox-setup`,
`sandbox-troubleshooting`, `settings-reference`), read on 25 December 2026. The
installed program was not used.

| Claude Code, as documented | OnlyBash |
| --- | --- |
| a sandboxed command connects through a proxy on the same computer, which "checks each host against your allowed and denied domains" | the same, for HTTP and HTTPS |
| `allowedDomains`: `example.com`, `*.example.com`, an address, each with an optional port; "A `*` inside or at the end of a name … matches nothing" | the same; an entry that would match nothing is an error, or named at the start in Claude Code's own object |
| `deniedDomains` wins | the same |
| another host: the permission mode decides. Manual and `acceptEdits` ask in the prompt "Network request outside of sandbox"; `dontAsk` blocks; `bypassPermissions` connects | refused in every mode, and offered after the turn |
| "Yes" allows the host for the session; "Yes, and don't ask again" adds a `WebFetch(domain:…)` allow rule | for the session, or always: added to `allowedDomains` in the user's settings |
| "The proxy checks hostnames, which can leave room for domain fronting" | the same |
| "The sandbox network proxy refused an allowed hostname that points to your own computer": list its address too | the same |
| "plain `ssh`, `dig`, and most database drivers ignore the sandbox network proxy" | the same; git over SSH too, which Claude Code lets through |
| `strictAllowlist`, `allowManagedDomainsOnly` | not there; named at the start |
