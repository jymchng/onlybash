//go:build !linux && !windows

package server

import "net"

// peerOrigin cannot tell here: only what the client itself sees in its
// environment (sandbox.InCommand) counts.
func peerOrigin(string, string, int) string { return "" }

// MarkDescendants does nothing here.
func MarkDescendants() {}

// socketOrigin is for the daemon's own socket, which only Linux has.
func socketOrigin(*net.UnixConn, int) string { return fromUnknown }
