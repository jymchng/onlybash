package model

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBetasHeader(t *testing.T) {
	t.Parallel()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("anthropic-beta"))
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	for _, h := range []map[string]string{nil, {"anthropic-beta": "one"}} {
		a, err := NewAnthropic(ProviderConfig{BaseURL: srv.URL, APIKey: "k", Headers: h})
		if err != nil {
			t.Fatal(err)
		}
		for _, betas := range []string{"", "two,three"} {
			_, _ = a.Complete(WithBetas(context.Background(), betas), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "x"}}})
		}
	}
	want := []string{"", "two,three", "one", "one,two,three"}
	if len(got) != 4 || [4]string(got) != [4]string(want) {
		t.Fatalf("%q, want %q", got, want)
	}
}
