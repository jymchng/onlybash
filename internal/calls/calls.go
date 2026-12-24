// Package calls has functions of the standard library as calls. The compiler
// copies the original into every place that uses it, with its growing of a
// buffer or a map: 80 to 300 bytes each time (PRD-036). They are for text and
// requests, not for what runs for each token or byte.
package calls

import (
	"net/http"
	"strings"
)

// SetHeader is h.Set(key, value).
//
//go:noinline
func SetHeader(h http.Header, key, value string) { h.Set(key, value) }

// Builder is a strings.Builder for text that is written once: a prompt, a
// notice, a page. What collects a streamed answer stays a strings.Builder.
type Builder struct{ strings.Builder }

//go:noinline
func (b *Builder) WriteString(s string) { b.Builder.WriteString(s) }

//go:noinline
func (b *Builder) WriteByte(c byte) error { return b.Builder.WriteByte(c) }

//go:noinline
func (b *Builder) WriteRune(r rune) { b.Builder.WriteRune(r) }
