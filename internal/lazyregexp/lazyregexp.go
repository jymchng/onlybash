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
	pattern string
	once    sync.Once
	re      *regexp.Regexp
}

// New returns pattern, not compiled yet. A bad pattern panics on every use;
// TestPatterns compiles every pattern in the repository.
//
// Keep it a plain struct literal: the compiler then writes the value into the
// program's data. A sync.OnceValue here is copied into every caller
// and was 100 KB of the program (TestNewIsOnlyData).
//
//go:noinline
func New(pattern string) *Regexp { return &Regexp{pattern: pattern} }

func (r *Regexp) get() *regexp.Regexp {
	r.once.Do(r.compile)
	if r.re == nil { // the first use panicked
		panic("lazyregexp: bad pattern " + r.pattern)
	}
	return r.re
}

func (r *Regexp) compile() { r.re = regexp.MustCompile(r.pattern) }

func (r *Regexp) MatchString(s string) bool { return r.get().MatchString(s) }

func (r *Regexp) FindStringSubmatch(s string) []string { return r.get().FindStringSubmatch(s) }

func (r *Regexp) FindString(s string) string { return r.get().FindString(s) }

func (r *Regexp) FindStringIndex(s string) []int { return r.get().FindStringIndex(s) }

func (r *Regexp) FindAllStringIndex(s string, n int) [][]int { return r.get().FindAllStringIndex(s, n) }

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
