package client

import (
	"net/http"
	"testing"
)

// The local daemon is never asked through a proxy, and never gets the
// client certificate; another server goes the usual way.
func TestLocalDaemonNeedsNoProxy(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:4711", "http://localhost:4711", "http://[::1]:4711"} {
		tr, ok := New(u).http.Transport.(*http.Transport)
		if !ok || tr.Proxy != nil || (tr.TLSClientConfig != nil && tr.TLSClientConfig.GetClientCertificate != nil) {
			t.Errorf("%s: %T", u, New(u).http.Transport)
		}
	}
	if _, ok := New("https://onlybash.corp.test").http.Transport.(*http.Transport); ok {
		t.Error("a distant server does not use the shared transport")
	}
}
