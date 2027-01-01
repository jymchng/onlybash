//go:build !linux && !windows

package server

import "net"

// peerOrigin cannot tell here: only what the client itself sees in its
// environment (sandbox.InCommand) counts.
func peerOrigin(string, string, int) string { return "" }

// MarkDescendants does nothing here.
func MarkDescendants() {}

// speakerOf cannot tell here either: what the client says of itself counts
// (ctlsock.Request.FromProgram).
func speakerOf(*net.UnixConn, int) speaker { return speaker{why: fromUnknown} }

// peerSession cannot tell here.
func peerSession(string, string, int) string { return "" }
