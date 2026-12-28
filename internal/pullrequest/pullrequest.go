// Package pullrequest reads the addresses of pull requests, and what commands
// say about them.
package pullrequest

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Ref names a pull request, or a merge request of GitLab: by its address, or
// by its number alone.
type Ref struct {
	Number int
	URL    string // without what follows the number; empty for a number
	GitLab bool   // its address is one of GitLab
}

// GitHub's /pull/7, Bitbucket's /pull-requests/7, GitLab's /-/merge_requests/7.
var address = lazyregexp.New(`^/[^\s?#]+?/(pull|pull-requests|-/merge_requests)/([0-9]{1,9})(?:/|$)`)

// Parse reads "7", "#7" or an address.
func Parse(s string) (Ref, bool) {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 10, 31); err == nil && n > 0 {
		return Ref{Number: int(n)}, true
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return Ref{}, false
	}
	m := address.FindStringSubmatch(u.EscapedPath())
	if m == nil {
		return Ref{}, false
	}
	n, _ := strconv.Atoi(m[2])
	if n == 0 {
		return Ref{}, false
	}
	return Ref{n, u.Scheme + "://" + strings.ToLower(u.Host) + strings.TrimSuffix(m[0], "/"), strings.HasPrefix(m[1], "-")}, true
}

// Names reports whether r means the pull request at link.
func (r Ref) Names(link string) bool {
	l, ok := Parse(link)
	return ok && l.Number == r.Number && (r.URL == "" || strings.EqualFold(l.URL, r.URL))
}

var (
	works   = lazyregexp.New(`(?:^|[\s;&|(])(?:gh\s+pr\s+(?:create|edit|comment|close|reopen|ready|merge|review)|glab\s+mr\s+(?:create|update|note|close|reopen|merge|approve))\b`)
	creates = lazyregexp.New(`(?:^|[\s;&|(])(?:gh\s+pr|glab\s+mr)\s+create\b`)
	pushes  = lazyregexp.New(`(?:^|[\s;&|(])(?:git\s+(?:-C\s+\S+\s+)?push|gh\s+pr\s+checkout)\b`)
	links   = lazyregexp.New(`https?://[^\s"'<>()\x00-\x1f\x7f]+`)
)

// Works reports whether command changes a pull request with gh or glab.
func Works(command string) bool { return works.MatchString(command) }

// Creates reports whether command opens a pull request with gh or glab.
func Creates(command string) bool { return creates.MatchString(command) }

// Pushes reports whether command pushes a branch or checks a pull request out:
// the branch may have one then.
func Pushes(command string) bool { return pushes.MatchString(command) }

// In is the address of the last pull request that a command's output names, or "".
func In(output string) string {
	found := links.FindAllString(output, -1)
	for i := len(found) - 1; i >= 0; i-- {
		if r, ok := Parse(found[i]); ok {
			return r.URL
		}
	}
	return ""
}
