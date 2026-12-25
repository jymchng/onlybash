//go:build !linux

package engine

// confine: only Linux has a way for a program to give up its rights that
// needs neither a permission nor an installed profile.
func confine() error { return nil }
