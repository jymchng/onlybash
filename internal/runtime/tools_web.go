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
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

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
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":    map[string]any{"type": "string", "format": "uri", "description": "The URL to fetch."},
					"prompt": stringSchema("What to find or extract from the page."),
				},
				"required": []string{"url", "prompt"},
			},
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
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Accept", "text/html,text/plain,text/markdown,application/json;q=0.9,*/*;q=0.5")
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
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":           stringSchema("The search query (at least 2 characters)."),
					"allowed_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only include results from these domains."},
					"blocked_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Never include results from these domains."},
				},
				"required": []string{"query"},
			},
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
			results, engine, err := search(ctx, cfg.Web, q)
			if err != nil {
				return errorResult("search failed: %v", err)
			}
			results = filterDomains(results, args.AllowedDomains, args.BlockedDomains)
			if len(results) > 10 {
				results = results[:10]
			}
			return toolResult{Data: map[string]any{"query": q, "engine": engine, "results": results, "count": len(results)}}
		},
	}
}

// search asks Brave Search when a key is configured, else Bing, then
// DuckDuckGo when Bing fails or finds nothing.
func search(ctx context.Context, w *WebConfig, q string) ([]SearchResult, string, error) {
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
		return r, "brave", err
	}
	if w == nil || w.SearchURL == "" || w.BingURL != "" {
		if r, err := bingSearch(ctx, w, bingURL, q); err == nil && len(r) > 0 {
			return r, "bing", nil
		}
	}
	r, err := ddgSearch(ctx, w, ddgURL, q)
	return r, "duckduckgo", err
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
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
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
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", key)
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
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", webUserAgent)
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
	if d, ok := envvar.Millis("ONLYBASH_WEBFETCH_CACHE_TTL_MS"); ok {
		return d
	}
	return webCacheTTL
}
