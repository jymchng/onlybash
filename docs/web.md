# The browser UI (`onlybash web`)

Read your conversations, answer them and approve what they ask, from a browser on this computer or on your phone.

```text
onlybash web [--addr 127.0.0.1:8081]     start it; ctrl+c ends it
onlybash web link                        an address for one more device
onlybash web devices                     who is signed in
onlybash web devices revoke ID|all       sign out at once, open pages too
```

It is a program of its own beside the daemon, and runs only while you let it run. The daemon's control key stays in that
program: no answer, page, cookie or address has it. A command, hook or MCP server that OnlyBash runs cannot start it, make
an address or change the devices. It prints an address to open; with that address a browser signs in, once.

`onlybash web link` prints an address of the server that was started last and still runs. The list of devices is
`~/.onlybash/web/web-devices.json`. It has hashes: who reads it cannot sign in with it. Who writes it can let a browser in:
OnlyBash asks you before a command or an edit that names it or its folder, whatever your rules, hooks, skills and
permission mode say, except in bypass mode. A program that puts the name together itself is held by the sandbox alone.

## Who can reach it

| How | What it needs |
| --- | --- |
| This computer: the default, `127.0.0.1` | nothing |
| Through `ssh -L` or another tunnel that ends at `localhost` | nothing; the port may differ |
| Any other address in `--addr` | `--cert FILE --key FILE`; the names in the certificate are the ones it answers to |
| Behind a proxy that does the TLS | `--behind-proxy https://name.example`: the address people open, said on purpose |

Without one of these it does not start, and says why. The setting `disableWebUI: true`, in the managed settings or your
own, forbids it, and ends one that runs within 10 seconds; a project's files can neither allow nor forbid it.

## From a phone

First what you give away. Whoever holds a phone that is signed in reads every conversation of this computer, of all projects,
with the output of the commands in them. They can write to them, and a conversation in `acceptEdits` or auto mode acts on
that without asking anybody. They can approve commands. So treat the phone as you would treat an open terminal: with a
lock, and with `onlybash web devices revoke ID` when it is lost. Start `onlybash web` when you need it and end it after.

The ways, the most careful one first:

1. **An SSH tunnel.** Nothing new is opened to anybody. In an SSH app that forwards ports, forward the phone's port 8081 to
   `127.0.0.1:8081` of this computer; from another computer it is `ssh -L 8081:127.0.0.1:8081 HOST`. Then `onlybash web`
   and open the address that it prints, on the phone.
2. **A private network** such as WireGuard or Tailscale. Only your own devices reach the address. The browser still needs
   TLS, so let the network's own proxy do it (`tailscale serve 8081`, with
   `onlybash web --behind-proxy https://NAME.TAILNET.ts.net`), or give a certificate as in 3.
3. **Your home network, with a certificate.** `onlybash web --addr 0.0.0.0:8443 --cert FILE --key FILE`. Everybody in the
   network can load the sign-in page. The phone has to know who signed the certificate; do not learn to tap a warning
   away, as somebody in between looks the same.
4. **A proxy that the internet reaches.** Everybody can load the sign-in page and try, and the proxy's owner can read all
   that goes through it. Put a sign-in of the proxy's own in front.

The address works once, so send it to the phone in a way that only you read, or type it: the page takes the letters behind
`code=` too.

### Behind a proxy

Leave `--addr` at `127.0.0.1` when the proxy runs on this computer. The proxy has to pass on the name that the browser
asked for; without it, each answer is `421 wrong_host`. For nginx, inside the `server` that has the certificate:

```nginx
location / {
    proxy_pass http://127.0.0.1:8081;
    proxy_set_header Host $http_host;
}
```

with `onlybash web --behind-proxy https://onlybash.example.com`, and the port when it is not 443. Buffers need no change:
the streams ask nginx not to hold them back, and say something every 15 seconds.

`onlybash doctor` says whether the browser UI runs, from where it can be reached and how many browsers are signed in.

## The page

The list has the conversations that **wait for you** first, then those that work, then the pinned ones, then the others, the newest
on top. Archived ones are behind a button at its end. On a phone a conversation takes the whole page; from 860 pixels on the list stands beside it.

* **The search** above the list looks through all conversations, also those that the list has not read yet: in their names,
  folders and first words, and in what you and OnlyBash said in them, not in the output of commands. It shows the first line
  that has the words, 50 conversations at most, the newest first; one that you archived is found too, and says so. It looks at the newest
  2,000 for at most 20 seconds, and says when that was not all. What a run added to your message for the model is not searched.
* **Calls** of tools are folded: one line for those that follow each other, with how many failed. Tap it for each command,
  and a command for its whole text and its output.
* **A question** takes the place of the message line, with what is asked above the choices, whole. One that would fill more than half of the page stands at the end of the conversation instead and scrolls with it:
  you come to its beginning, its choices are behind its text, and what came before is above it. *The question ↓* brings you back to it. For the first 0.6 seconds,
  and again after its choices changed or moved by themselves, a tap on it does not count, so that one meant for something else approves nothing. For the choices that hold for longer,
  go to the terminal.
* **A message** to a turn that runs is read after its present step. One that you send before the
  conversation is read waits for that, and goes once. One that could not be sent, or that no turn has read,
  stays with *Send again*; it is never sent twice.
* **`@`** in the message line offers the files and folders of the conversation's folder, as in the terminal: without what git
  ignores (unless `respectGitignore` is `false`), and without files that a `Read` rule under `deny` or `ask` is about. Choose with the
  arrow keys and Enter or Tab, or tap; Escape puts the list away. A file that you name so goes along with its content, under the
  same rules as in the terminal. Only files below that folder: name another one without the `@`, and OnlyBash reads it with a command, by the rules of the conversation's mode. A name in
  a text that you pasted brings nothing along, and `fileSuggestion` is not run for a browser. Agents and MCP servers are not offered.
* **`/`** at the beginning of a message offers the commands, by the terminal's own list. These work here:

  | Command | What it does here |
  | --- | --- |
  | your skills and own commands | sent as a message, as in the terminal; while a turn runs, they wait for its end |
  | `/compact [instructions]` | has the conversation summarized to free context, when no turn runs |
  | `/clear` (`/new`, `/reset`) | opens **New conversation** with this one's folder chosen; this one stays in the list |
  | `/btw <question>`, `/recap` | the answer stands in a frame in the conversation, does not join it, and is gone when you leave the page. No tool is used, and the flags with which a terminal opened the conversation since (`--restricted`, `--bare`, `--safe-mode` and others) count. A next `/btw` knows the last five |
  | `/context`, `/usage` | the page behind **⋯**, with what fills the context and what the conversation cost |
  | `/model`, `/effort`, `/rename` | that page, too |
  | `/rewind`, `/diff`, `/resume`, `/search` | the pages for it |

  Any other command of OnlyBash's says that it is for the terminal, and how to go on there. An unknown one is not sent. A path such as
  `/etc/hosts` is text. `!` stays in the terminal: a message that begins with it is only a message. The prompts and skills of MCP servers are not in the
  list, but work when you type them.
* **Pictures**: `+` beside the message line takes them from the camera or the files of the phone, and pasting works too; at
  most 10 with one message. The page draws each anew before it is sent, at most 2576 pixels wide or high. So nothing that a
  camera writes into a file goes along, such as the place where it was taken, and an animation is its first picture. As in the
  terminal they go with a new turn: while one runs, the message waits on the page until it is over, and goes back into the
  message line when you leave the conversation. Reload the page and pictures that were not sent are gone.
* **New** begins a conversation, once you allowed it on your computer: `"webUINewConversations": true` in your own
  settings; the page cannot turn it on, a project's file has no say, and the managed settings can forbid it. It offers the
  folders in which you had a conversation in a terminal on this computer, links followed. Left out are your home folder and
  those above it, worktrees that OnlyBash made, folders whose settings name an `agent`, and conversations that ran as an
  agent of the server or that you did not begin. So is a git repository that you have not trusted, and a folder with
  settings that need your trust and do not have it: a browser is not asked about that. Any other folder has nothing to
  trust, and is offered. It begins in manual mode, or in plan or dontAsk where the settings there say so, never in a wider
  one, and without the flags of the conversation that you had there last; the page names those. The model is that conversation's, and the
  effort that of your settings, until you choose others under *Model and effort*: of the models that the provider offers and that your settings and the folder's allow, and up to their `maxEffortLevel`. A [level of your own](configuration.md#a-level-of-your-own) from the terminal stays to choose in its conversation; with a limit it is refused here. Where they deny that conversation's model, the page names one of the others to begin with. It gets a [title](tui.md#titles) as one that began in the terminal. After that
  it is a conversation as any other, for the terminal too.
* **⋯**, at the top of a conversation, has its **name** to change; the **model** that its next turn runs on, of those that its provider
  offers and your [settings](configuration.md) allow; the **effort**, which goes with your next message that begins a turn and holds until it is
  changed, here or by a terminal that sends its own; and the **cost** of its turns so far. **Pin** puts the conversation on top of the list, **Archive** takes it out;
  the same button takes that back, and the terminal's list has it, too. Neither deletes anything; the terminal's [agents hub](tui.md) does that. But a pin keeps a conversation
  from the [cleanup](configuration.md#deleting-old-conversations): with `cleanupPeriodDays` set, one that you no longer pin is deleted when it was not used for that long. A hook around a
  [model switch](configuration.md#hooks) runs as in the terminal, and its question is shown. Another provider would get all that was said,
  so change to one in the terminal, with `/model`. A conversation without permission checks has its name, its place in the list and its cost there only.
* **The plan and the task list** of a conversation stand beside the answer from 1200 pixels on, and folded above the message line on
  a smaller page: the last plan, with what you said to it, and the last list, also after its turn and when the page is loaded again. A list of
  which all is done goes with its turn.
* **Going back** to before one of your messages is under **⋯**. Choose the message, and what goes back: the conversation, the files of the
  project, or both, as with [`/rewind`](api.md#rewind). The page then says what would happen, with the names of the files, before
  there is a button that does it. The conversation is cut before the message, for good, and the message goes into the message line.
  Files that something else changed since stay as they are; to put those back, too, use `/rewind` in the terminal. The last restore of files
  can be taken back in the same place. A conversation without permission checks cannot go back from here, and none while a turn runs.
  A terminal that has the conversation open draws it anew.
* **Changes**, at the top of a conversation, are the files that changed in its project folder since it began, by its turns,
  by you or by another program; tap one for its diff. While a turn runs they are as they are at that moment, and *Read again* reads them anew. It is to read only. The files are those of OnlyBash's
  [snapshots](api.md#rewind), so what git ignores and folders that were added are not there. A file that may hold secrets is
  only named: by its name or folder (`.env`, `*.pem`, `secrets/`, `db-password.txt` and the like), by an old name of it, by
  the same content as such a file, or by a `Read` rule under `deny` or `ask`. That goes by names: a secret in another file is
  shown, and what the agent read or wrote stands in the conversation. At most 500 files and 256 KiB of one; `/diff` in the
  terminal shows more.
* **When a question waits** its conversation is counted in the page's title, and a phone vibrates shortly while the page is
  open (an iPhone cannot do that for a page). Nothing is sent when the page is closed: a browser is then reached only
  through the push service of its maker, so your computer would have to send to an outside service each time.
  A [`Notification` hook](configuration.md#hooks) can call a service that you choose yourself.
* **Without a connection** the page says so and goes on by itself where it was. A page that you do not look at holds no
  connection; it catches up when you come back.
* **Long conversations** open at the end; earlier entries come as you scroll up.
* Links lead to `http` and `https` only and say where when their words do not. Pictures in an answer are links, too: showing
  one would tell its server that you have seen it.

| Key | Does |
| --- | --- |
| `Tab`, `Enter` | everything can be reached and done with them |
| `Up`, `Down` in the list | the conversation above or below; `Up` from the first goes to the search, `Down` from there to what it found |
| `Escape` in the search | ends it: the list is back |
| `Enter` in the message line | sends; `Shift+Enter` is a new line. On a phone `Enter` is a new line and the button sends |
| `Ctrl+Enter`, `Cmd+Enter` | sends, on a phone's keyboard too |

It follows the device's dark or light colours and its wish for less motion, and works with a screen reader: questions, the
end of a turn and a message that was not sent are read out, the text of an answer as it is written is not.

## Threat model

| Who | What they try | What stops it |
| --- | --- | --- |
| Another site in the same browser | a request with your cookie (CSRF) | `SameSite=Strict`; `Origin` must be this page's own for each POST; a request that the browser marks as from another site (`Sec-Fetch-Site`) is refused; the key in `X-OnlyBash-Web`, which another site can neither read nor send |
| | a name of its own that leads to 127.0.0.1 (DNS rebinding) | `Host` must be one that this server answers to, else `421` before anything else is looked at |
| | showing the page in a frame and catching taps | `frame-ancestors 'none'` |
| Another program on a port of this computer, such as a project's development server | it gets the cookie: browsers send one to every port of a name | the cookie alone opens nothing; the key is kept by the page's own origin, which includes the port |
| Another person on the network | reading along; trying codes | nothing is bound to the network without TLS; codes have 160 random bits; tries are limited |
| Who finds the address later | signing in with it | a code works once and for 5 minutes; it is behind `#`, so no server, proxy or `Referer` sees it; the page takes it out of the address bar at once |
| Who has a lost phone | going on | `onlybash web devices revoke`; a device not used for 7 days, or 30 days old, is signed out |
| A conversation with hostile text | running as a script in the page | a Content-Security-Policy without inline scripts, styles or other sites, and with Trusted Types; the page puts text in as text |
| | hiding what is to be approved | the server writes invisible and direction characters out, as the terminal does |
| A signed-in browser | reading files through the changes | the diff is made of snapshots; the name it asks for is only compared; what may hold secrets stays on the server |
| | filling the disk, or reading files, with pictures | the limits [below](#writing); a picture is checked before it is kept, under a name that the server makes; a message takes only names that its own device got |
| | sending a conversation to another provider or model | only a model that the conversation's own provider offers and the settings allow; the hooks around a switch run |
| | cutting a conversation or putting files back | only by a message of that conversation, after a dry run and a second yes; no file that something else changed is overwritten; none without permission checks; each is in the log, and the files can be taken back |
| | beginning conversations where it likes | off unless your settings allow it; the browser names a conversation, never a folder; the folder and the trust in it are looked at again right before the start; no mode is taken from the browser; each start is in the log |
| A stolen device | doing more than you would | the list of routes below; no approval that lasts; no messages to a conversation without permission checks |
| A flood | filling memory, or keeping you out | limits on connections, streams, sizes and tries; the daemon is another process, with limits of its own |

What it does not stop: a program that runs as you on this computer can read OnlyBash's files, with or without this.
What this server is told counts as your word, so whoever has a browser's cookie and key speaks as you. OnlyBash keeps neither in
a file, its log, the arguments or the environment of a process, only their hashes. But when that browser runs on this
computer, both are in its own profile folder, and the address to sign in with stands in the terminal that printed it, good for one
use within 5 minutes. A command of the agent that runs outside the [sandbox](configuration.md#command-sandbox) could read them
there; the sandbox does not hide a browser's profile unless you name it under `filesystem.denyRead`.

The limits: 512 connections and 64 from one address of another computer, 200 open streams and 32 of one device; 10 wrong codes a minute from one address (a right one
always works); 120 requests a minute from one address without signing in, 1,200 of one device. Behind a proxy, all come from
the proxy's address. A browser that reads nothing for 20 seconds loses its stream.

## Contract

The server and the page (`internal/webui`) are written against this. The two change it only together.

All bodies are JSON. Errors have the form of the [API](api.md): `{"error":{"code","message"}}`; `message` is a sentence to
show.

### Every request

* `Host` is one that the server answers to, else `421 wrong_host`.
* A POST has an `Origin` of its own, else `403 wrong_origin`; `Content-Type: application/json`, else `415`; and at most
  256 KiB, else `413`.
* All of `/web` and `/v1` but `POST /web/sign-in` needs the session cookie **and** the header `X-OnlyBash-Web` with the
  key from the sign-in, else `401 signed_out`; `503 devices` when the list of devices cannot be read, which opens nothing but does not mean signed out. A stream too: read it with `fetch`, as `EventSource` cannot send the header.
* What is not listed here is `403 not_allowed`, whatever the daemon can do.
* `429 slow_down` has `Retry-After`, in seconds.

### Signing in

The address is `http://HOST/#code=XXXX`. The page removes the code from the address bar before it does anything else.

| Request | Answer |
| --- | --- |
| `POST /web/sign-in {"code","attempt"}`, with `X-OnlyBash-Web: 1` | `200 {"key","device"}` and the cookie (`HttpOnly`, `SameSite=Strict`, `Path=/`, `Secure` over https; its name has the port). `401 bad_code` for a wrong, used or old code, all with the same words; `429`. `attempt` (optional) is a secret of 32 to 64 letters and digits that the page makes for its try: with the same code and the same secret the same answer comes again for a minute, for a page whose answer was lost |
| `GET /web/me` | `200 {"device","version"}` or `401` |
| `POST /web/sign-out {}` | `204`; the device is forgotten and its streams end. `500` when that could not be written down: the browser is still signed in, and the page says so |

The page keeps `key` in `localStorage`, and removes it on `401`. The key alone opens nothing either.

### Reading

| Request | Query | Notes |
| --- | --- | --- |
| `GET /v1/sessions` | `limit`, `after`, `order` | always slim |
| `GET /web/folders` | | `{"folders":[{"like","folder","mode","left"}]}`: where a conversation can begin. `like` is your last one there, `left` the flags of it that the new one begins without. `"off"` with a sentence when the setting does not allow any |
| `GET /v1/sessions/{id}` | | with `permission_mode`, and `cannot_send`, a sentence, when a message is refused |
| `GET /v1/sessions/{id}/transcript` | `tail`, `offset`, `limit`; at most 200 entries, and 50 without any | `{"entries","total","offset"}` |
| `GET /web/sessions/{id}/about` | `new=1`: what a new conversation there can begin with, once that is allowed | `{"title","pinned","archived","model","provider","models","no_models","effort","efforts","most","effort_fixed","cannot_send","cost":{"turns","tokens","usd","unpriced"},"context":{"tokens","compacts","window","parts":[{"name","tokens"}]}}`: `context` is from the last answer, absent before the first; `models` are those that `POST …/model` takes, `most` the highest effort of each model that your settings or the folder's have a limit for (`maxEffortLevel`), `effort` the last turn's, absent for the model's own; `usd` is absent when nothing had a price |
| `GET /web/sessions/{id}/commands` | `new=1` for a new conversation there | `{"commands":[{"name","aliases","does","hint","act"}],"off"}`: `act` is `send` for a skill or own command, `terminal`, or what the page does. `off`: the conversation runs with `--disable-slash-commands`. `403` where a message is refused |
| `POST /web/sessions/{id}/files {"query","new"}` | | `{"files":[…]}`: at most 30 names below the conversation's folder that fit `query` (at most 300 characters), the best first; a folder ends in `/`. No content. With `"new":true` they are for a new conversation there, which then has to be allowed; `403` where a message is refused |
| `GET /web/sessions/{id}/plan` | | `{"plan","answer","todos":[{"content","status","owner"}]}`: the last plan (`exit_plan_mode`) as you left it, `answer` is `approved`, `declined` or absent; the last `todo_write` list, or the list that the conversation shares with its agents |
| `GET /web/sessions/{id}/rewind` | | `{"prompts":[{"task_id","text","files","insertions","deletions","can_restore_files","reason"}],"files_off","can_undo","cannot"}`, as in the [API](api.md#rewind), only those with a `task_id`; `cannot` is a sentence when `POST …/rewind` would be refused |
| `GET /web/sessions/{id}/changes` | `path` | see below; `503 busy` when another one takes long |
| `POST /web/search {"query"}` | | `{"found":[{"session_id","title","input","folder","archived","at","role","text"}],"searched","more","unread"}`: 2 to 200 characters, in any case. `input` is the beginning of the last prompt, `folder` only the folder's name; `role` and `text` are of the line that has the words, absent when the name has them. `more`: not all were looked at, or there are more than 50. `503 busy` while another search runs. It changes nothing; it is a POST so that the words are in no address |
| `GET /v1/tasks` | `session_id`, `state`, `roots`, `latest_per_session`, `limit`, `after`, `order` | always slim |
| `GET /v1/tasks/{id}` | | with `result` and `error` |
| `GET /v1/approvals` | `state=pending`, `task_id`, `session_id` | |
| `GET /v1/tasks/{id}/events/stream` | `after_seq`, or the header `Last-Event-ID` | as in [Streaming format](api.md#streaming-format) |
| `GET /v1/events/stream` | `session_id` | as in [Change notifications](api.md#change-notifications-get-v1eventsstream), and `web.reload`: something may have been missed, read again |

Another parameter is `400`. An answer has the names of the [API](api.md), and only these fields:

* session: `session_id`, `title`, `branch`, `model`, `status`, `background`, `pinned`, `archived`, `created_at`, `updated_at`;
* task: `task_id`, `session_id`, `parent_task_id`, `state`, `input`, `result`, `error`, `created_at`, `started_at`,
  `finished_at`, `spent`, and of `metadata` only `project_dir`;
* transcript entry: `role`, `content`, `files`, `notices`, `tool_calls`, `tool_call_id`, `name`, `timestamp`, `model`,
  `task_id`, `notice`, `stopped`. `content` of a user entry is what the person typed, and is absent when nobody typed it:
  what the run added for the model, instructions among it, is not sent. `files` and `notices` are those of `shown`;
* event: as it is, but `question.asked` has the questions as below. The page shows a `model.delta`'s `display`, what a
  [`MessageDisplay` hook](configuration.md#hooks) made of the text, in place of `text`; opened later or loaded again, a conversation has the original.

`GET /web/sessions/{id}/changes` answers `{"files":[{"path","was","state","added","removed","bytes","secret"}],"more","behind","reason"}`:
`state` is `new`, `deleted`, `renamed`, `binary`, `link`, `submodule` or two of them, or absent; `bytes` is the size of a binary
file; of one with `"secret": true` nothing else is told; `"more": true` says that files are missing; `"behind": true` that what the running turn changed is; `reason` says why nothing is known. With
`path`, exactly as in the list, it answers that file with `lines`, those of its patch from the first `@@` on, and `cut` when some or
the ends of some are missing. Another name is `404`: it is only looked for in the patch, never on the disk.

A browser opens six connections to one address over plain http. A page that is not visible should close its streams, and go
on with `Last-Event-ID` when it is.

### Writing

| Request | Answer |
| --- | --- |
| `POST /web/sessions/{id}/send {"text","id"}` | `202 {"task_id","queued"}`. The running turn reads it (`queued: true`), or a new turn starts, with the conversation's own agent, permission mode, folder and flags. `id` is made by the page, 8 to 64 letters, digits, `-` and `_`; the same one again sends nothing more and answers the same, and is `409 conflict` with another text. With `"again": true`, for a message whose answer did not come, that holds also when `onlybash web` was started anew meanwhile. At most 100,000 characters. `"effort"`, one of `about`'s or `auto`, is for the turn that it begins and those after; `403 effort_denied` above `most`, `409 effort_fixed` where a variable of the terminal sets it. `403 not_from_browser` with a sentence for a conversation in `bypassPermissions` `"mentions":[…]` are the words after `@` in the text that a person typed or chose, at most 100: those that name something below the conversation's folder go along with their content, by its rules, and any other is only text. |
| `POST /web/sessions/{id}/title {"title"}` | `200 {"title"}`; at most 120 bytes, `""` takes the name away |
| `POST /web/sessions/{id}/model {"model","confirmed"}` | `200 {"model","messages"}`, from the next turn on; `messages` are the hooks'. `403 not_offered` for one that `about` does not list, `403 not_from_browser` as in `send`, `409 confirm_required` with a hook's question |
| `POST /web/sessions/{id}/rewind {"task_id","scope","dry_run","tree","confirmed"}` or `{"undo":true,…}` | `200 {"scope","conversation","problem","restored","deleted","kept","failed","more","tree","input"}`. `scope` is `conversation`, `files` or `both`; with `"dry_run": true` it says what would happen. Else `409 confirm_required` without `"confirmed": true`, and `409 look_first` when files go back without the dry run's `tree`; `409 rewind_conflict` when one of them changed since. Files that something else changed are in `kept`: they are never overwritten from here. `input` is the message, for writing it anew. `403 not_from_browser` as in `send`; `409 session_busy` while a turn runs |
| `POST /web/pictures`, the bytes of one | `201 {"name"}`, for `"pictures": [names]` in `send`, at most 10. `Content-Type: application/octet-stream`; a PNG, JPEG, GIF or WebP of at most 32 MB, with its `Content-Length`, else `413 too_large`, `422 bad_picture` or `411`. One at a time for a device and three for all, else `429`; at most 10 pictures and 64 MB of a device that are not sent, else `409 too_many`. A name is good for one message of the same device, for an hour and until it signs out or `onlybash web` ends; then the file is deleted. `send` answers `409 turn_runs` while a turn runs, `409 picture_gone` for a name that is not good, and `409 no_pictures` when the model cannot see them |
| `POST /web/conversations {"like","text","id","model","effort"}` | `202 {"task_id","session_id"}`. Begins a conversation in the folder of the conversation `like`; the setting, the folder and the trust are looked at again. `id` and `mentions` as in `send`; `model` is one of `about?new=1`, or `""` for its usual one, else `403 not_offered`, and `effort` a level, else `403 effort_denied` when it is above `most`; with another text, folder, model or effort it is `409 conflict`; after a new start of `onlybash web` only another text is. `403 off`, or `403 folder` with the reason. Five in 10 minutes for a device, else `429` |
| `POST /web/sessions/{id}/list {"pinned"}` or `{"archived"}` | `200 {"pinned","archived"}`. Where the conversation stands in the list. Nothing is deleted, but a pin also keeps it from the cleanup (`cleanupPeriodDays`) |
| `POST /web/sessions/{id}/compact {"instructions"}` | `200 {"before","after","messages"}`, in tokens, after up to 10 minutes. It goes on when the browser goes away. `409` while a turn runs, or when there is nothing to summarize |
| `POST /web/sessions/{id}/aside {"question","earlier":[{"question","answer"}]}` or `{"recap":true}` | `200 {"answer"}`, after up to 3 minutes. It is asked in a copy of the conversation, without tools; the copy is deleted, also when the browser goes away. `503` while two others are answered, `502 no_answer` with the reason when its turn failed |
| `POST /v1/tasks/{id}/cancel {}` | `200`, or `409` when it is over |
| `POST /v1/approvals/{id}/answer {"answers","comment","confirmed"}` | `200`; `409 conflict` when it was answered already, here or elsewhere; `403 not_from_browser` for an answer that is not offered; `409 confirm_required` when `confirmed` is missing |
| `POST /v1/approvals/{id}/decision {"decision":"denied"}` | `200`; only `denied` |
| `POST /v1/approvals/{id}/hold {}` | `204`: somebody is here, lift the time limit |

Nothing else of the API's bodies is taken; another field is `400`. The text of a message is text: a `!` or `@` at its start
runs no command and reads no file.

### Questions

A question has the text and the choices that the terminal shows, but:

* A choice that holds for longer than this one action is not offered: "don't ask again", a saved rule, another permission
  mode. Nor is one that needs the terminal's computer, such as signing in to an MCP server or opening its link. The
  question then has `"in_terminal": true`: say that there are more choices in the terminal. The server knows such a choice
  by what the runtime says of it, not by its words, and leaves out what it does not know.
* Every choice that lets something happen has `"confirm"`, a sentence, also where the terminal asks once: a phone in a
  pocket taps, too. Show it, and send the answer with `"confirmed": true` only after a second tap.
* Whoever answers first decides. The others get `409`, and `question.answered` in the stream closes the question.

A question without a `kind`, or with the kind `plan` or `mcp_server`, takes the person's own words, unless it has
`"closed": true`; one with the kind `permission` takes a choice only, and a `comment` where the choice has `"comment": true`.

### Files

`internal/webui` has the page (`dist/`, embedded) and `func Handler() http.Handler`, which serves it at `/` with its
Content-Security-Policy and cache headers. Nobody has to be signed in to load it, so it holds nothing of a conversation.
The server takes `/web` and `/v1`.

The page is plain HTML, CSS and JavaScript modules, without a build step and without anything from another address:

| File | What it does |
| --- | --- |
| `index.html`, `boot.js` | the page says that it loads before any script or style is there; `boot.js` starts the rest, and says what did not come |
| `api.js` | the only one that knows the server's addresses; reads streams and comes back after a loss |
| `store.js`, `list.js`, `find.js` | the conversations and what waits for you; the list; the search |
| `talk.js`, `entries.js`, `question.js` | one conversation; what entries and events say; the questions |
| `about.js` | its name, model, effort and cost |
| `plan.js` | its plan and its task list |
| `back.js` | going back to an earlier message |
| `complete.js` | what the line offers after `@` and `/` |
| `run.js` | what a command does in a conversation |
| `changes.js` | what a conversation changed |
| `pictures.js` | pictures of a message: drawn anew, shown, sent |
| `new.js` | a new conversation |
| `words.js` | what `about.js`, `back.js`, `changes.js`, `complete.js`, `find.js`, `new.js`, `run.js`, `pictures.js` and `plan.js` say; words of new parts go there |
| `markdown.js`, `dom.js`, `text.js` | elements from an agent's text, which only ever goes in as text |

`go test ./internal/webui` checks the headers and the files (nothing inline, no other address, no way to make markup from a
string, the contrast of the colours) and runs the modules' tests when `node` is installed. `testdata/walk.mjs` is a walk
through the page in a browser, against the stand-in server of `standin_test.go`; it says how to start both. `browser_test.go`
opens the page in the Chrome that is installed, with files that are slow or do not come; `TestBrowserUI` in `test/e2e` walks
through it with the built program.
