//go:build !unix

package main

// typedWaits is not known here: a console counts the mouse and its windows too.
func typedWaits(uintptr) bool { return false }
