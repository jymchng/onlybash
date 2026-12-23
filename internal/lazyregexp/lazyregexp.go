// Package lazyregexp compiles package-level regular expressions on first
// use. Every onlybash process, a shell completion or a hook included, runs
// all package initialisers; compiling the patterns there was most of that
// work, and a process uses few of them.
package lazyregexp

import (
	"regexp"
	"sync"
)

// Regexp is a pattern compiled when first used. It is safe for concurrent use.
type Regexp struct {
	get func() *regexp.Regexp
}

// New returns pattern, not compiled yet. A bad pattern panics on first use;
// TestPatterns compiles every pattern in the repository.
func New(pattern string) *Regexp {
	return &Regexp{get: sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })}
}

func (r *Regexp) MatchString(s string) bool { return r.get().MatchString(s) }

func (r *Regexp) FindStringSubmatch(s string) []string { return r.get().FindStringSubmatch(s) }

func (r *Regexp) FindAllString(s string, n int) []string { return r.get().FindAllString(s, n) }

func (r *Regexp) FindAllStringSubmatch(s string, n int) [][]string {
	return r.get().FindAllStringSubmatch(s, n)
}

func (r *Regexp) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return r.get().FindAllStringSubmatchIndex(s, n)
}

func (r *Regexp) ReplaceAllString(src, repl string) string {
	return r.get().ReplaceAllString(src, repl)
}

func (r *Regexp) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return r.get().ReplaceAllStringFunc(src, repl)
}

func (r *Regexp) Split(s string, n int) []string { return r.get().Split(s, n) }
