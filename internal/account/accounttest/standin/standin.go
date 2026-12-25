// Package standin points the account package of a test to a stand-in website.
package standin

import (
	"os"
	_ "unsafe" // for go:linkname

	"github.com/jymchng/onlybash/internal/account"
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

// SignIn signs a whole test program in, as ONLYBASH_LOGIN_TOKEN does.
func SignIn() {
	publicKeys = accounttest.PublicKeys
	_ = os.Setenv(account.TokenVar, accounttest.Token(account.Automation))
	account.TakeEnv()
}
