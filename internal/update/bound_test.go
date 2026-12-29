package update

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDownloadHasAnEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		many := make([]byte, 1<<20)
		for r.Context().Err() == nil {
			if _, err := w.Write(many); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	if _, err := download(t.Context(), srv.URL+"/x.tar.gz"); err == nil || !strings.Contains(err.Error(), "larger than 256 MB") {
		t.Fatal(err)
	}
}
