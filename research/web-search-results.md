# Why `web_search` returned results that had nothing to do with the question

Checked on 2026-12-25 from a cloud machine (card P12).

## The request

What the tool sends when there is no key for Brave:

```
GET https://www.bing.com/search?q=<query>
User-Agent: Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130 Safari/537.36
Accept-Language: en-US,en;q=0.9
```

Ten questions, each asked once with that request and once with the Chromium
installed on the same machine (headless, new profile).

## The pages

All ten answers to the tool were `HTTP 200`, 121 to 128 KB, with ten
`b_algo` results, the question in the title and in the search box, a
plausible number of hits, and no word of a check for robots.

| Question | The tool's results | Chromium's results |
|---|---|---|
| golang http server graceful shutdown | profiles on a job network | sugar substitutes for baking |
| postgres index only scan visibility map | medical pages in French | no page (two tries timed out) |
| python asyncio gather exception handling | Python in general | no page (two tries timed out) |
| bubbletea textinput cursor blink | help for YouTube TV | crypto escrow services |
| rust borrow checker mutable reference in loop | Rust in general, and the game | the same |
| what is the capital of Australia | right | right |
| kubernetes pod stuck terminating finalizers | Kubernetes in general | the same |
| latest stable Node.js version | pages of a social network | the front page of Wikipedia |
| git rebase onto example | Git in general | the same |
| how does the HTTP Retry-After header work | forum posts about Bing | a French bank |

## The cause

- The parser is right: titles, links and snippets are the ones on the page.
- The request is right: the page repeats the question unchanged.
- The results are Bing's. It serves this machine results that belong to
  another question, or to the first word alone, and says nothing about it. A
  real browser on the same machine gets them too, so it is not the shape of
  the request. Not checked: a browser on a home connection.
- DuckDuckGo, asked for three of the ten, answered `HTTP 202` with a check
  for robots each time.

So nothing in the request can be repaired. OnlyBash does not try to pass as
a person: it leaves out what does not fit, says so, and offers a search that
is meant for programs.

## The rule for "does not fit"

Words of the question without the common ones ("how", "the", …) are looked
for in title, snippet and address. A result stays when it has two of them, or
one when the question has at most two. Other forms of a word count (the first
five letters decide), plain numbers do not, and Chinese, Japanese, Korean and
Thai are compared by characters.
On the ten saved pages it drops all results of the nine wrong pages and keeps
all ten of the right one. The card asked for one shared word; four of the
nine wrong pages have the first word and nothing else, so one is not enough.

A word of six letters or more in the title or address is enough alone, unless
it is the first of the question: a good page can be in another language, and
the wrong pages that matched one word all matched the first.

What it cannot see: a wrong page with such a word or with two of the words,
and a good page that shares only the first word or none.

Three of the pages, cut to four results, are the test data in
`internal/runtime/testdata/websearch/`.

## Claude Code

From its public [tools reference](https://code.claude.com/docs/en/tools-reference):
WebSearch uses Anthropic's own search, up to eight searches a call, and
returns titles and addresses. Another search is added as an MCP server.
Anthropic's API offers that search as the
[web search tool](https://platform.claude.com/docs/en/agents-and-tools/tool-use/web-search-tool);
`"webSearch": "provider"` uses its basic version, `web_search_20250305`,
which needs no code execution. The search is billed by the API in addition to
the tokens.
