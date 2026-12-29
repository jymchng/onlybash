//go:build !linux && !windows

package server

// peerOrigin cannot tell here: only what the client itself sees in its
// environment (sandbox.InCommand) counts.
func peerOrigin(string, string, int) string { return "" }

// MarkDescendants does nothing here.
func MarkDescendants() {}
