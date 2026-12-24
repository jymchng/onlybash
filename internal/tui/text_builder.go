package tui

import "strings"

// textBuilder is a strings.Builder for drawing. The compiler inlines the
// writes of a strings.Builder with the growing of its buffer, about 80 bytes
// at each of the many writes of this package (PRD-036); these are calls. What
// collects a streamed answer, or writes byte by byte, stays a strings.Builder.
type textBuilder struct{ strings.Builder }

//go:noinline
func (b *textBuilder) WriteString(s string) { b.Builder.WriteString(s) }

//go:noinline
func (b *textBuilder) WriteByte(c byte) error { return b.Builder.WriteByte(c) }

//go:noinline
func (b *textBuilder) WriteRune(r rune) { b.Builder.WriteRune(r) }
