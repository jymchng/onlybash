// Package standin points the account package of a test to a stand-in website.
package standin

import (
	_ "unsafe" // for go:linkname

	_ "github.com/jymchng/onlybash/internal/account" // has the variables
	"github.com/jymchng/onlybash/internal/account/accounttest"
)

//go:linkname origin github.com/jymchng/onlybash/internal/account.origin
var origin string

//go:linkname publicKeys github.com/jymchng/onlybash/internal/account.publicKeys
var publicKeys string

// Start serves a site and points this process to it until stop.
func Start() (s *accounttest.Site, stop func()) {
	s = accounttest.Start()
	o, k := origin, publicKeys
	origin, publicKeys = s.URL, accounttest.PublicKeys
	return s, func() { origin, publicKeys = o, k; s.Close() }
}
