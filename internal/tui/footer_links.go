package tui

// Links in the footer for IDs in what the agent wrote and its tools printed
// (footerLinksRegexes). Go's regular expressions take time in proportion to the
// text, so no pattern can hold up the screen. What matched may come from
// anywhere: it cannot choose where the link leads beyond its own place in the
// address, and where the terminal shows no links the address is written out.

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	footerLinksMost = 5         // on the screen, the newest
	footerLinkText  = 256 << 10 // of one text
	footerLinkLabel = 40        // cells
)

type footerLink struct{ label, url string }

type footerLinks struct {
	rules []footerRule
	found []footerLink // the newest first
	shows bool         // the terminal shows links
}

type footerRule struct {
	re         *regexp.Regexp
	url, label string
}

var linkPlaceholder = lazyregexp.New(`\{(\w+)\}`)

// compile leaves out what cannot be used, and says why for the first.
func (l *footerLinks) compile(set []config.FooterLink) (bad error) {
	l.rules, l.shows = nil, showsLinks(envvar.Get)
	for i, s := range set {
		re, err := regexp.Compile(s.Pattern)
		scheme, _, _ := strings.Cut(s.URL, "://")
		switch {
		case err != nil:
		case s.Type != "" && s.Type != "regex":
			err = errs.Errorf("the type must be regex")
		case s.Pattern == "":
			err = errs.Errorf("it has no pattern")
		case scheme != "https" && scheme != "http":
			err = errs.Errorf("the url must begin with https:// or http://")
		}
		if err != nil {
			if bad == nil {
				bad = errs.Errorf("footerLinksRegexes[%d] is not used: %w", i, err)
			}
			continue
		}
		l.rules = append(l.rules, footerRule{re, s.URL, s.Label})
	}
	return bad
}

// findFooterLinks looks for them in text of the turn.
func (m *model) findFooterLinks(text string) {
	l := &m.aside.links
	if len(l.rules) == 0 || text == "" {
		return
	}
	if len(text) > footerLinkText {
		text = text[len(text)-footerLinkText:]
	}
	text = stripANSI(text)
	for _, r := range l.rules {
		all := r.re.FindAllStringSubmatch(text, -1)
		for _, match := range all[max(0, len(all)-4*footerLinksMost):] {
			link, ok := r.link(match)
			if !ok {
				continue
			}
			found := slices.DeleteFunc(slices.Clone(l.found), func(f footerLink) bool { return f == link })
			l.found = append([]footerLink{link}, found[:min(len(found), footerLinksMost-1)]...)
		}
	}
}

func (r *footerRule) link(match []string) (link footerLink, ok bool) {
	fill := func(template string, value func(before, v string) string) string {
		var b strings.Builder
		at := 0
		for _, p := range linkPlaceholder.FindAllStringSubmatchIndex(template, -1) {
			b.WriteString(template[at:p[0]])
			if i := r.re.SubexpIndex(template[p[2]:p[3]]); i >= 0 {
				b.WriteString(value(b.String(), match[i]))
			} else {
				b.WriteString(template[p[0]:p[1]])
			}
			at = p[1]
		}
		return b.String() + template[at:]
	}
	good := true
	link.url = fill(r.url, func(before, v string) string {
		_, rest, ok := strings.Cut(before, "://")
		inPath := strings.Contains(rest, "/")
		if !ok || slices.Contains(strings.Split(v, "/"), "..") || !inPath && strings.Trim(v, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			good = false // it would lead somewhere else
		}
		v = url.PathEscape(v)
		for _, c := range []string{"&", "=", "+", "@", ":", "$", ";", ","} {
			v = strings.ReplaceAll(v, c, url.QueryEscape(c))
		}
		return strings.ReplaceAll(v, "%2F", "/")
	})
	u, err := url.Parse(link.url)
	if !good || err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || strings.ContainsFunc(link.url, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return link, false
	}
	label := match[0]
	if r.label != "" {
		label = fill(r.label, func(_, v string) string { return v })
	}
	link.label = ansi.Truncate(termtext.Printable(strings.Join(strings.Fields(label), " ")), footerLinkLabel, "…")
	return link, link.label != ""
}

func (m *model) footerLinksShown() bool { return m.aside.links.shows && !m.styles.plain }

func (m *model) drawFooterLink(f footerLink) string {
	return m.styles.dim.lipgloss().Underline(true).UnderlineSpaces(true).Render(f.label)
}

// footerLinkRow is their row under the footer, none without any.
func (m *model) footerLinkRow(width int) []string {
	var row strings.Builder
	cells := 0
	for _, f := range m.aside.links.found {
		text, plain := "", f.label+" "+f.url
		if m.footerLinksShown() {
			text, plain = m.drawFooterLink(f), f.label
		} else {
			text = m.styles.dim.Render(plain)
		}
		n := ansi.StringWidth(plain)
		if cells > 0 {
			if n+3+cells > width-4 {
				break // whole ones only
			}
			row.WriteString(m.styles.dim.Render(" · "))
			cells += 3
		}
		row.WriteString(text)
		cells += n
	}
	if cells == 0 {
		return nil
	}
	return []string{row.String()}
}

// linkFooter makes links of them. It comes after the filter, which lets no
// link through.
func (m *model) linkFooter(screen string) string {
	if len(m.aside.links.found) == 0 || !m.footerLinksShown() {
		return screen
	}
	for i := len(m.aside.links.found) - 1; i >= 0; i-- {
		f := m.aside.links.found[i]
		text := m.drawFooterLink(f)
		if at := strings.LastIndex(screen, text); at >= 0 {
			screen = screen[:at] + "\x1b]8;;" + f.url + "\x1b\\" + text + "\x1b]8;;\x1b\\" + screen[at+len(text):]
		}
	}
	return screen
}
