//go:build !linux

package server

// peerOrigin cannot tell here: only the client's own look at its environment
// (sandbox.InCommand) refuses.
func peerOrigin(string, string, int) string { return "" }
