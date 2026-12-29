package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWanted(t *testing.T) {
	day := func(n int) time.Time { return time.Now().Add(-time.Duration(n) * 24 * time.Hour) }
	first := []Release{{Tag: "v1.4.0", At: day(0)}, {Tag: "v1.3.9", At: day(6)}}
	for len(first) < 100 {
		first = append(first, Release{Tag: "v1.3.8", At: day(1)})
	}
	second := []Release{{Tag: "v1.3.5", At: day(8), Early: true}, {Tag: "v1.3.4", At: day(9), Draft: true}, {Tag: "nightly", At: day(9)}, {Tag: "v1.3.2", At: day(9)}, {Tag: "v1.3.3", At: day(10)}, {Tag: "v1.2.0", At: day(30)}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any
		switch {
		case strings.HasSuffix(r.URL.Path, "/latest"):
			out = first[0]
		case r.URL.Query().Get("page") == "1":
			out = first
		case r.URL.Query().Get("page") == "2":
			out = second
		default:
			out = []Release{}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	was := apiBase
	apiBase = srv.URL
	defer func() { apiBase = was }()

	for _, tc := range []struct{ channel, low, want, problem string }{
		{"", "", "v1.4.0", ""},
		{"latest", "1.4.0", "v1.4.0", ""},
		{"latest", "1.4.1", "", "v1.4.0 is older than 1.4.1, the oldest version"},
		{"stable", "", "v1.3.3", ""},
		{"stable", "v1.3.3", "v1.3.3", ""},
		{"stable", "1.4.0", "", "the settings allow"},
		{"stable", "soon", "v1.3.3", ""},
		{"beta", "", "", `"beta" is not valid`},
	} {
		rel, err := Wanted(context.Background(), tc.channel, tc.low)
		if tc.problem != "" {
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Errorf("%v: %v %v", tc, rel, err)
			}
		} else if err != nil || rel.Tag != tc.want {
			t.Errorf("%v: %+v %v", tc, rel, err)
		}
	}
	if rel, err := Wanted(context.Background(), "stable", "", "1.3.9"); err == nil {
		t.Errorf("below the administrator's: %v", rel)
	}
	second = nil
	if _, err := Wanted(context.Background(), "stable", ""); err == nil || !strings.Contains(err.Error(), "no release is a week old") {
		t.Error(err)
	}
}
