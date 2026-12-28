package runtime

// web_fetch and web_search, with Claude Code's WebFetch and WebSearch
// contracts: web_fetch reads a page and answers a prompt about it with the
// agent's own model; web_search returns result titles, links and snippets.
// They run in the server, as Claude Code's do; settings "webTools": false
// withholds them, and approval policies gate them like other tools.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/netenv"
)

// WebConfig points the web tools at their services; the zero value uses the
// public ones. Tests point them at local servers.
type WebConfig struct {
	_      [0]func()
	Client *http.Client
	// SearchURL is DuckDuckGo's HTML endpoint; BraveURL is Brave Search's
	// API, used when BraveKey (or $BRAVE_API_KEY) is set.
	SearchURL string
	BingURL   string
	BraveURL  string
	BraveKey  string
	// AllowHTTP keeps http:// URLs as they are (tests); otherwise they are
	// upgraded to https://.
	AllowHTTP bool
}

const (
	webFetchMax     = 10 << 20  // bytes read from a page
	webContentLimit = 100 << 10 // page text handed to the model
	webCacheTTL     = 15 * time.Minute
	webUserAgent    = "OnlyBash/1.0 (+https://github.com/jymchng/onlybash)"
)

//go:noinline
func (w *WebConfig) client() *http.Client {
	if w != nil && w.Client != nil {
		return w.Client
	}
	return &http.Client{
		Transport: netenv.Default(),
		Timeout:   30 * time.Second,
		// Redirects to another host are reported to the model, as Claude
		// Code does, rather than followed silently.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// webCache keeps fetched pages for webCacheTTL.
var webCache = struct {
	sync.Mutex
	pages map[string]webPage
}{pages: map[string]webPage{}}

type webPage struct {
	_       [0]func()
	text    string
	at      time.Time
	status  int
	ctype   string
	finalTo string
}

type webFetchArgs struct {
	URL    string `json:"url"`
	Prompt string `json:"prompt"`
}

func (e *EngineImpl) webFetchTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name: "web_fetch",
			Description: "Fetch a web page and answer a question about it.\n" +
				"- Takes a URL and a prompt; the page is fetched, converted from HTML to text, and the prompt is answered from it by a model. The answer is returned, not the raw page.\n" +
				"- The URL must be fully formed; http is upgraded to https. Results are cached for 15 minutes.\n" +
				"- When the page redirects to another host, you are told the new URL: fetch it with a new call.\n" +
				"- The content is read-only and may be summarised if it is long. For GitHub and other sites with a command-line client, prefer bash with that client.",
			Parameters: objectSchema(map[string]any{
				"url":    map[string]any{"type": "string", "format": "uri", "description": "The URL to fetch."},
				"prompt": stringSchema("What to find or extract from the page."),
			}, "url", "prompt"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args webFetchArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			u, err := url.Parse(strings.TrimSpace(args.URL))
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return errorResult("url must be a full http(s) URL")
			}
			if u.Scheme == "http" && (cfg.Web == nil || !cfg.Web.AllowHTTP) {
				u.Scheme = "https"
			}
			if r := e.permit(ctx, cfg, permWeb, "web_fetch", u.String(), false); r != nil {
				return *r
			}
			page, err := fetchPage(ctx, cfg.Web, u.String())
			if err != nil {
				return errorResult("fetch %s: %v", u, err)
			}
			if page.finalTo != "" {
				return toolResult{Data: map[string]any{
					"url": u.String(), "redirect": page.finalTo, "status": page.status,
					"message": fmt.Sprintf("The page redirects to a different host: %s. To read it, call web_fetch again with that URL.", page.finalTo),
				}}
			}
			data := map[string]any{"url": u.String(), "status": page.status, "content_type": page.ctype, "bytes": len(page.text)}
			text := page.text
			if len(text) > webContentLimit {
				text = text[:webContentLimit] + "\n…[truncated]"
			}
			if strings.TrimSpace(args.Prompt) == "" || cfg.Provider == nil {
				data["content"], _ = truncateOutput(text, e.toolOutputBudget(cfg), "content")
				return toolResult{Data: data}
			}
			complete := cfg.complete
			if complete == nil { // the tool used outside a run
				complete = cfg.Provider.Complete
			}
			resp, err := complete(ctx, model.Request{
				Model:    agentModel(cfg),
				System:   "You answer questions about a web page from its content alone. Be concise and quote the page where it matters. Do not reproduce long passages verbatim.",
				Messages: []model.Message{{Role: model.RoleUser, Content: "Web page content from " + u.String() + ":\n---\n" + text + "\n---\n\n" + args.Prompt}},
			})
			if err != nil {
				data["content"], _ = truncateOutput(text, e.toolOutputBudget(cfg), "content")
				data["note"] = "the page could not be summarised: " + err.Error()
				return toolResult{Data: data}
			}
			data["result"] = strings.TrimSpace(resp.Message.Content)
			return toolResult{Data: data}
		},
	}
}

// fetchPage gets a page (from the cache when fresh) as text.
func fetchPage(ctx context.Context, w *WebConfig, target string) (webPage, error) {
	webCache.Lock()
	if p, ok := webCache.pages[target]; ok && time.Since(p.at) < webFetchCacheTTL() {
		webCache.Unlock()
		return p, nil
	}
	webCache.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return webPage{}, err
	}
	calls.SetHeader(req.Header, "User-Agent", webUserAgent)
	calls.SetHeader(req.Header, "Accept", "text/html,text/plain,text/markdown,application/json;q=0.9,*/*;q=0.5")
	res, err := w.client().Do(req)
	if err != nil {
		return webPage{}, err
	}
	defer res.Body.Close()
	page := webPage{at: time.Now(), status: res.StatusCode, ctype: res.Header.Get("Content-Type")}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		if loc, err := res.Location(); err == nil {
			page.finalTo = loc.String()
			return page, nil
		}
	}
	if res.StatusCode >= 400 {
		return webPage{}, errs.Errorf("HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, webFetchMax))
	if err != nil {
		return webPage{}, err
	}
	if strings.Contains(page.ctype, "html") || looksLikeHTML(body) {
		page.text = htmlToText(string(body))
	} else {
		page.text = string(body)
	}
	webCache.Lock()
	webCache.pages[target] = page
	webCache.Unlock()
	return page, nil
}

func looksLikeHTML(b []byte) bool {
	head := strings.ToLower(string(b[:min(len(b), 512)]))
	return strings.Contains(head, "<html") || strings.Contains(head, "<!doctype html")
}

var (
	reDropBlocks = lazyregexp.New(`(?is)<(script|style|noscript|svg|head|template|iframe)\b.*?</\s*(script|style|noscript|svg|head|template|iframe)\s*>`)
	reComments   = lazyregexp.New(`(?s)<!--.*?-->`)
	reHeading    = lazyregexp.New(`(?i)<h([1-6])\b[^>]*>`)
	reBreaks     = lazyregexp.New(`(?i)<(br|hr)\b[^>]*>|</?(p|div|section|article|header|footer|nav|main|aside|table|tr|ul|ol|pre|blockquote|h[1-6]|dl|dt|dd|figure|figcaption)\b[^>]*>`)
	reListItem   = lazyregexp.New(`(?i)<li\b[^>]*>`)
	reCell       = lazyregexp.New(`(?i)</t[dh]\s*>`)
	reLink       = lazyregexp.New(`(?is)<a\b[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a\s*>`)
	reTags       = lazyregexp.New(`(?s)<[^>]+>`)
	reSpaces     = lazyregexp.New(`[ \t\f\v\r]+`)
	reBlankLines = lazyregexp.New(`\n\s*\n\s*\n+`)
)

// htmlToText turns a page into readable, markdown-like text: headings as
// "#", list items as "- ", links as "text (url)".
func htmlToText(s string) string {
	s = reComments.ReplaceAllString(s, "")
	s = reDropBlocks.ReplaceAllString(s, "")
	s = reHeading.ReplaceAllStringFunc(s, func(m string) string {
		n := int(reHeading.FindStringSubmatch(m)[1][0] - '0')
		return "\n\n" + strings.Repeat("#", n) + " "
	})
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		parts := reLink.FindStringSubmatch(m)
		text := strings.TrimSpace(reTags.ReplaceAllString(parts[2], ""))
		href := parts[1]
		if text == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			return text
		}
		return text + " (" + href + ")"
	})
	s = reListItem.ReplaceAllString(s, "\n- ")
	s = reCell.ReplaceAllString(s, " | ")
	s = reBreaks.ReplaceAllString(s, "\n")
	s = reTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	s = strings.Join(lines, "\n")
	s = reBlankLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

type webSearchArgs struct {
	Query          string   `json:"query"`
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
}

// SearchResult is one web_search hit.
type SearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
	Age     string `json:"age,omitempty"`
}

func (e *EngineImpl) webSearchTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name: "web_search",
			Description: "Search the web and return result titles, links and snippets.\n" +
				"- Use it for information beyond your training data: current events, recent releases, documentation that may have changed.\n" +
				"- Read a promising result with web_fetch.\n" +
				"- allowed_domains keeps only results from those domains; blocked_domains drops them.\n" +
				fmt.Sprintf("- Today's date is %s: use it when a query is about recent information.", time.Now().Format("2006-01-02")),
			Parameters: objectSchema(map[string]any{
				"query":           stringSchema("The search query (at least 2 characters)."),
				"allowed_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only include results from these domains."},
				"blocked_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Never include results from these domains."},
			}, "query"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args webSearchArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			q := strings.TrimSpace(args.Query)
			if len(q) < 2 {
				return errorResult("query must be at least 2 characters")
			}
			if r := e.permit(ctx, cfg, permWeb, "web_search", q, false); r != nil {
				return *r
			}
			allowed, blocked := bareDomains(args.AllowedDomains), bareDomains(args.BlockedDomains)
			if cfg.ProviderSearch && cfg.Provider != nil && cfg.Provider.Name() == "anthropic" {
				return providerSearch(ctx, cfg, q, allowed, blocked)
			}
			results, engine, leftOut, err := search(ctx, cfg.Web, q)
			if err != nil {
				return errorResult("search failed: %v%s", err, searchAdvice)
			}
			if len(results) == 0 {
				return toolResult{Data: map[string]any{"query": q, "engine": engine, "results": []SearchResult{}, "count": 0,
					"note": fmt.Sprintf("No good result (%d left out)%s", leftOut, searchAdvice)}}
			}
			results = filterDomains(results, allowed, blocked)
			if len(results) > 10 {
				results = results[:10]
			}
			data := map[string]any{"query": q, "engine": engine, "results": results, "count": len(results)}
			if leftOut > 0 {
				data["left_out"] = leftOut // did not fit the query
			}
			return toolResult{Data: data}
		},
	}
}

// searchAdvice follows what a search without a good result says.
const searchAdvice = `: the public search pages often answer programs with pages that have nothing to do with the question, and those are left out. Search again with other words, or read a page whose address you know with web_fetch; do not answer as if you had found something. If it goes on, tell the user that a search with a key works better: BRAVE_API_KEY, or "webSearch": "provider" in the settings with the Anthropic API.`

// providerSearch has the provider's API search. The results are its own;
// what the model there wrote about them comes along.
func providerSearch(ctx context.Context, cfg *Config, q string, allowed, blocked []string) toolResult {
	complete := cfg.complete
	if complete == nil { // the tool used outside a run
		complete = cfg.Provider.Complete
	}
	only := blocked
	if len(allowed) > 0 {
		only = nil // the API takes one list; filterDomains does the other
	}
	resp, err := complete(ctx, model.Request{
		Model:      agentModel(cfg),
		System:     "You are a search tool. Search the web for the query, then say in a few sentences what the results answer. Search again with other words only if the results do not fit.",
		Messages:   []model.Message{{Role: model.RoleUser, Content: "Search the web for: " + q}},
		MaxTokens:  2048,
		NoThinking: true,
		Search:     &model.Search{MaxUses: 8, Allowed: allowed, Blocked: only},
	})
	if err != nil {
		return errorResult("the provider's search failed: %v", err)
	}
	if len(resp.Found) == 0 && resp.SearchError != "" {
		return errorResult("the provider's search failed: %s", resp.SearchError)
	}
	results := make([]SearchResult, 0, len(resp.Found))
	for _, p := range resp.Found {
		if !slices.ContainsFunc(results, func(r SearchResult) bool { return r.URL == p.URL }) {
			results = append(results, SearchResult{Title: p.Title, URL: p.URL, Age: p.Age})
		}
	}
	results = filterDomains(results, allowed, blocked)
	results = results[:min(len(results), 20)]
	return toolResult{Data: map[string]any{"query": q, "engine": "anthropic", "results": results, "count": len(results), "summary": strings.TrimSpace(resp.Message.Content)}}
}

// bareDomains are the domains in list, each once: models also write them as
// addresses or as "*.example.com".
func bareDomains(list []string) (out []string) {
	for _, d := range list {
		d = strings.ToLower(strings.TrimSpace(d))
		if _, rest, ok := strings.Cut(d, "://"); ok {
			d = rest
		}
		d, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimPrefix(d, "*."), "www."), "/")
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// commonWords say nothing about what a question is about.
const commonWords = " a an and are as at be by can do does for from how i in is it its my not of on or the to was what when where which who why will with you your www com "

// plainLetters takes the accents and the scheme of an address away.
var plainLetters = strings.NewReplacer("https://", " ", "http://", " ",
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "î", "i", "ï", "i",
	"ñ", "n", "ó", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o", "ú", "u", "û", "u", "ü", "u", "ß", "ss")

// wordsOf are the different words of s, a lower-case text. In a script that
// does not part words with spaces, or adds endings to them, each character
// is one.
func wordsOf(s string) (out []string) {
	add := func(w string) {
		if w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }) {
		start := 0
		for i, r := range w {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
				add(w[start:i])
				start = i + utf8.RuneLen(r)
				add(w[i:start])
			}
		}
		add(w[start:])
	}
	return out
}

// askedWords are the words that say what q is about: not the common ones,
// and numbers and single letters only when there is nothing else.
func askedWords(q string) []string {
	all := slices.DeleteFunc(wordsOf(q), func(w string) bool { return strings.Contains(commonWords, " "+w+" ") })
	if out := slices.DeleteFunc(slices.Clone(all), func(w string) bool {
		return len(w) == 1 || strings.Trim(w, "0123456789") == ""
	}); len(out) > 0 {
		return out
	}
	return all
}

// isCode reports a word such as "e0502" or "ts2345", which says enough alone.
func isCode(w string) bool {
	return len(w) >= 4 && strings.ContainsAny(w, "0123456789") && strings.Trim(w, "0123456789") != ""
}

// sameWord also takes other forms of a word: "pods", "terminate" for
// "terminating".
func sameWord(a, b string) bool {
	if a == b || isCode(a) {
		return a == b
	}
	x, y := []rune(a), []rune(b)
	n := min(len(x), len(y), 5)
	return n >= 4 && string(x[:n]) == string(y[:n]) || n >= 2 && (a+"s" == b || b+"s" == a)
}

// fitting are the results that share words with the question q: two, or one
// when it has at most two. Bing answers many a program with other pages than
// q asks for, often for the first word alone
// (research/web-search-results.md). A long word that is not the first is
// enough alone in a title or address: the page can be in another language.
func fitting(q string, in []SearchResult) []SearchResult {
	asked := askedWords(plainLetters.Replace(strings.ToLower(q)))
	need := min(1, len(asked))
	if len(asked) > 2 {
		need = 2
	}
	out := in[:0:0]
	for _, r := range in {
		text := plainLetters.Replace(strings.ToLower(r.Title + " " + r.Snippet + " " + r.URL))
		head := plainLetters.Replace(strings.ToLower(r.Title + " " + r.URL))
		has, n := wordsOf(text), 0
		for i, w := range asked {
			if i > 0 && utf8.RuneCountInString(w) >= 6 && strings.Contains(head, w) {
				n = need
				break
			}
			if len(w) >= 5 && strings.Contains(text, w) || slices.ContainsFunc(has, func(h string) bool { return sameWord(w, h) }) {
				n++
				if isCode(w) {
					n++
				}
			}
		}
		if n >= need {
			out = append(out, r)
		}
	}
	return out
}

// search asks Brave Search when a key is configured, else Bing, then
// DuckDuckGo when Bing fails or finds nothing that fits. leftOut counts the
// results that do not fit.
func search(ctx context.Context, w *WebConfig, q string) (results []SearchResult, engine string, leftOut int, err error) {
	key := os.Getenv("BRAVE_API_KEY")
	braveURL, ddgURL := "https://api.search.brave.com/res/v1/web/search", "https://html.duckduckgo.com/html/"
	bingURL := "https://www.bing.com/search"
	if w != nil && w.BingURL != "" {
		bingURL = w.BingURL
	}
	if w != nil {
		if w.BraveKey != "" {
			key = w.BraveKey
		}
		if w.BraveURL != "" {
			braveURL = w.BraveURL
		}
		if w.SearchURL != "" {
			ddgURL = w.SearchURL
		}
	}
	if key != "" {
		r, err := braveSearch(ctx, w, braveURL, key, q)
		return r, "brave", 0, err
	}
	if w == nil || w.SearchURL == "" || w.BingURL != "" {
		if r, err := bingSearch(ctx, w, bingURL, q); err == nil && len(r) > 0 {
			fit := fitting(q, r)
			leftOut = len(r) - len(fit)
			if len(fit) > 0 {
				return fit, "bing", leftOut, nil
			}
			// Bing answered, so DuckDuckGo refusing is not a failed search.
			r, _ = ddgSearch(ctx, w, ddgURL, q)
			fit = fitting(q, r)
			return fit, "bing, duckduckgo", leftOut + len(r) - len(fit), ctx.Err()
		}
	}
	r, err := ddgSearch(ctx, w, ddgURL, q)
	fit := fitting(q, r)
	return fit, "duckduckgo", len(r) - len(fit), err
}

var (
	reBingResult  = lazyregexp.New(`(?is)<li class="b_algo"(.*?)</li>`)
	reBingTitle   = lazyregexp.New(`(?is)<h2[^>]*>\s*<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reBingSnippet = lazyregexp.New(`(?is)<p[^>]*>(.*?)</p>`)
)

// browserUA is sent to Bing, which serves its plain HTML results to it.
const browserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130 Safari/537.36"

func bingSearch(ctx context.Context, w *WebConfig, endpoint, q string) ([]SearchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?q="+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	calls.SetHeader(req.Header, "User-Agent", browserUA)
	calls.SetHeader(req.Header, "Accept-Language", "en-US,en;q=0.9")
	res, err := w.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errs.Errorf("bing: HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var out []SearchResult
	for _, blk := range reBingResult.FindAllStringSubmatch(string(body), -1) {
		t := reBingTitle.FindStringSubmatch(blk[1])
		if t == nil {
			continue
		}
		r := SearchResult{URL: bingTarget(html.UnescapeString(t[1])), Title: htmlToText(t[2])}
		if p := reBingSnippet.FindStringSubmatch(blk[1]); p != nil {
			r.Snippet = htmlToText(p[1])
		}
		if r.URL != "" && r.Title != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

// bingTarget unwraps Bing's click-through link (/ck/a?…&u=a1<base64url>).
func bingTarget(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if !strings.HasSuffix(u.Hostname(), "bing.com") {
		return href
	}
	enc := u.Query().Get("u")
	if !strings.HasPrefix(enc, "a1") {
		return ""
	}
	dec, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc[2:], "="))
	if err != nil {
		return ""
	}
	return string(dec)
}

func braveSearch(ctx context.Context, w *WebConfig, endpoint, key, q string) ([]SearchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?count=10&q="+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	calls.SetHeader(req.Header, "Accept", "application/json")
	calls.SetHeader(req.Header, "X-Subscription-Token", key)
	res, err := w.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errs.Errorf("brave search: HTTP %d", res.StatusCode)
	}
	var body struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(body.Web.Results))
	for _, r := range body.Web.Results {
		out = append(out, SearchResult{Title: htmlToText(r.Title), URL: r.URL, Snippet: htmlToText(r.Description)})
	}
	return out, nil
}

var (
	reDDGResult  = lazyregexp.New(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet = lazyregexp.New(`(?is)<a[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>`)
)

func ddgSearch(ctx context.Context, w *WebConfig, endpoint, q string) ([]SearchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader("q="+url.QueryEscape(q)))
	if err != nil {
		return nil, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/x-www-form-urlencoded")
	calls.SetHeader(req.Header, "User-Agent", webUserAgent)
	res, err := w.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errs.Errorf("duckduckgo: HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	links := reDDGResult.FindAllStringSubmatch(string(body), -1)
	snippets := reDDGSnippet.FindAllStringSubmatch(string(body), -1)
	out := make([]SearchResult, 0, len(links))
	for i, l := range links {
		r := SearchResult{URL: ddgTarget(html.UnescapeString(l[1])), Title: htmlToText(l[2])}
		if i < len(snippets) {
			r.Snippet = htmlToText(snippets[i][1])
		}
		if r.URL != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

// ddgTarget unwraps DuckDuckGo's redirect link (//duckduckgo.com/l/?uddg=…).
func ddgTarget(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if t := u.Query().Get("uddg"); t != "" {
		return t
	}
	if strings.Contains(u.Host, "duckduckgo.com") && strings.HasPrefix(u.Path, "/y.js") {
		return "" // an ad
	}
	return href
}

// filterDomains applies allowed/blocked domain lists (subdomains match).
func filterDomains(in []SearchResult, allowed, blocked []string) []SearchResult {
	match := func(host string, list []string) bool {
		host = strings.ToLower(strings.TrimPrefix(host, "www."))
		for _, d := range list {
			d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "www."))
			if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
				return true
			}
		}
		return false
	}
	out := in[:0:0]
	for _, r := range in {
		u, err := url.Parse(r.URL)
		if err != nil {
			continue
		}
		if len(allowed) > 0 && !match(u.Hostname(), allowed) {
			continue
		}
		if match(u.Hostname(), blocked) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// webFetchCacheTTL is ONLYBASH_WEBFETCH_CACHE_TTL_MS (Claude Code's
// CLAUDE_CODE_WEBFETCH_CACHE_TTL_MS), else 15 minutes.
func webFetchCacheTTL() time.Duration {
	if ms, ok := envvar.Digits(envvar.WebFetchCache); ok {
		return time.Duration(min(ms, math.MaxInt32)) * time.Millisecond
	}
	return webCacheTTL
}
