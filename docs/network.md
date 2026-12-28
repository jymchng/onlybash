# Company network: proxies and certificates

OnlyBash reads the variables Claude Code documents
([network configuration](https://code.claude.com/docs/en/network-config)), so
a set-up made for it works as it is. `onlybash doctor` shows what is used,
under "Proxy and certificates", and never shows a user name or password.

| Variable | What it does |
| --- | --- |
| `HTTPS_PROXY` | Proxy for `https://` addresses: `http://HOST:PORT`, or `http://USER:PASSWORD@HOST:PORT` |
| `HTTP_PROXY` | Proxy for `http://` addresses, and for `https://` ones when `HTTPS_PROXY` is not set |
| `NO_PROXY` | Hosts reached without the proxy, separated by commas or spaces |
| `NODE_EXTRA_CA_CERTS` | PEM file with your company's certificate authorities. They are trusted besides the system's |
| `ONLYBASH_CLIENT_CERT`, `ONLYBASH_CLIENT_KEY` | PEM files with the client certificate and its key, for servers that ask for one |
| `ONLYBASH_CLIENT_KEY_PASSPHRASE` | Passphrase of an encrypted key |

The proxy variables work in lower case too. For the client certificate Claude
Code's own names (`CLAUDE_CODE_CLIENT_CERT`, `CLAUDE_CODE_CLIENT_KEY`,
`CLAUDE_CODE_CLIENT_KEY_PASSPHRASE`) are read as well; OnlyBash's name wins.

## Set it up

Put the variables into `~/.onlybash/settings.json`, so that they count however
OnlyBash is started, then run `onlybash restart`:

```json
{
  "env": {
    "HTTPS_PROXY": "http://proxy.example.com:3128",
    "NO_PROXY": "localhost,.example.com,10.0.0.0/8",
    "NODE_EXTRA_CA_CERTS": "/etc/ssl/company-ca.pem"
  }
}
```

They win over the same variables of your shell, and those in the
[managed settings](configuration.md#env-and-the-shell) over both. A settings file that a
repository brings along cannot set any of these.

## Which process counts

One background process per person, the daemon, sends the requests to models,
MCP servers and web pages and installs plugins from the TUI. It has the
variables of the shell that **started** it. A variable you set later does not
reach it: OnlyBash then says which ones the daemon does not have.
`onlybash restart` from your shell gives them to it. A new password in
`HTTPS_PROXY` is not noticed, since passwords are not written down: run
`onlybash restart` after you change one.

`onlybash update`, `onlybash plugin install`, `onlybash mcp list` and
`--server URL` send their requests themselves, with your shell's variables.

The connection to the daemon stays on this computer. It never goes through a
proxy, whatever the variables say; neither does any other request to
`localhost`, `127.0.0.1` or `::1`.

## Details

* **`NO_PROXY`**: `example.com` stands for that host and its subdomains,
  `.example.com` and `*.example.com` for the subdomains only, `10.0.0.0/8` for
  a range of addresses, `*` for every host. `:PORT` at the end limits an entry
  to a port.
* **Signs such as `@`, `:`, `/` or `#` in a password** are written as `%40`,
  `%3A`, `%2F` and `%23`.
* **Proxies that want NTLM or Kerberos** are not supported: run a local helper
  for them and name that in `HTTPS_PROXY`. `socks5://` addresses work here;
  Claude Code does not accept them.
* **`http://` addresses do not use `HTTPS_PROXY`.** They are mostly servers on
  your own network. Claude Code's page names one order for all requests; set
  `HTTP_PROXY` too if such an address needs the proxy.
* **Certificates are always checked.** There is no setting that switches this
  off, and `NODE_TLS_REJECT_UNAUTHORIZED` is not read.
* **The client certificate** is read anew for each connection, so a renewed
  file needs no restart. A key encrypted with PBES2 and AES (what `openssl
  pkcs8 -topk8` writes) or in OpenSSL's older form can be used.
* **Plugins are fetched by `git`**, which gets the same proxy, authorities and
  client certificate. Its own settings `http.sslCAInfo`, `GIT_SSL_CAINFO` and
  `GIT_SSL_CERT` win. It cannot use a key with a passphrase. On Windows, give
  git the authority yourself: `git config --global http.sslCAInfo FILE`.
* **Remote hosts with `caFile`** trust only that file.

## When it fails

| It says | What to do |
| --- | --- |
| `HTTPS_PROXY is not a proxy address` | Write it as `http://HOST:PORT`; look for signs in the password that need `%` |
| `The proxy … does not answer` | Correct `HTTPS_PROXY` |
| `The proxy … wants a user name and password` | Add `USER:PASSWORD@` before the host in `HTTPS_PROXY` |
| `The proxy … refuses the user name or password` | Correct them there |
| `The proxy … does not let … through` | Ask who runs the proxy, or add the host to `NO_PROXY` |
| `The certificate of … is not trusted` | Set `NODE_EXTRA_CA_CERTS` to your company's CA file |
| `… wants a client certificate` | Set `ONLYBASH_CLIENT_CERT` and `ONLYBASH_CLIENT_KEY` |
| `The running daemon does not have this terminal's …` | `onlybash restart` |

After a change to a variable: `onlybash restart`.
