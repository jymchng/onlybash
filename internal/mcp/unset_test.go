package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestUnsetVariables(t *testing.T) {
	t.Parallel()
	env := map[string]string{"SET": "v", "EMPTY": "", "API_KEY": "mine", "GITHUB_TOKEN": "gh", "ANTHROPIC_API_KEY": "s3cret", "NPM_TOKEN": "s3cret",
		"ANTHROPIC_BASE_URL": "https://gw.example", "ONLYBASH_BASE_URL": "https://me:s3cret@gw.example"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	for in, want := range map[string]struct {
		local, remote string
		unset         []string
	}{
		"${SET}-${GONE}-${GONE}":        {"v-${GONE}-${GONE}", "v-${GONE}-${GONE}", []string{"GONE"}},
		"${GONE:-d}${EMPTY:-d}${SET%x}": {"d${SET%x}", "d${SET%x}", nil},
		"${API_KEY}${GITHUB_TOKEN}":     {"minegh", "minegh", nil},
		"a${ANTHROPIC_API_KEY:-d}b":     {"as3cretb", "ab", nil},
		"a${NPM_TOKEN}b":                {"as3cretb", "ab", nil},
		"${ANTHROPIC_BASE_URL}/mcp":     {"https://gw.example/mcp", "https://gw.example/mcp", nil},
		"${ONLYBASH_BASE_URL}/mcp":      {"https://me:s3cret@gw.example/mcp", "/mcp", nil},
	} {
		c, unset := ServerConfig{Command: in, Args: []string{in}, Env: map[string]string{"A": in}}.Expanded(lookup)
		if c.Command != want.local || c.Args[0] != want.local || c.Env["A"] != want.local || !slices.Equal(unset, want.unset) {
			t.Errorf("%s: %+v, unset %q", in, c, unset)
		}
		c, unset = ServerConfig{URL: in, Headers: map[string]string{"A": in}}.Expanded(lookup)
		if c.URL != want.remote || c.Headers["A"] != want.remote || !slices.Equal(unset, want.unset) {
			t.Errorf("%s, remote: %+v, unset %q", in, c, unset)
		}
	}
	// A login that is not set is empty too, and nobody is told.
	c, unset := ServerConfig{URL: "u", Headers: map[string]string{"A": "Bearer ${AWS_BEARER_TOKEN_BEDROCK}"}}.Expanded(lookup)
	if c.Headers["A"] != "Bearer " || unset != nil {
		t.Errorf("%+v, unset %q", c, unset)
	}
}

// The server gets the text as written, and the status names the variable.
func TestServerWithAnUnsetVariable(t *testing.T) {
	t.Parallel()
	got := make(chan string, 9)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("X-Team")
		http.Error(w, "no", http.StatusTeapot)
	}))
	defer srv.Close()
	m := &Manager{Lookup: func(string) (string, bool) { return "", false }}
	defer m.Close()
	_, st := m.Tools(context.Background(), []Entry{{Name: "a", Config: ServerConfig{URL: srv.URL, Headers: map[string]string{"X-Team": "${OB_TEAM}"}}}}, "")
	if h := <-got; h != "${OB_TEAM}" || !reflect.DeepEqual(st[0].Unset, []string{"OB_TEAM"}) {
		t.Errorf("it was sent %q; %+v", h, st)
	}
	if n := UnsetNote(st[0].Unset); !strings.Contains(n, "OB_TEAM") {
		t.Errorf("note %q", n)
	}
}

func TestMaxResultSize(t *testing.T) {
	t.Parallel()
	for meta, want := range map[string]int{
		"": 0, `{}`: 0, `{"anthropic/maxResultSizeChars":200000}`: 200000, `{"anthropic/maxResultSizeChars":9e9}`: 500000,
		`{"anthropic/maxResultSizeChars":"x"}`: 0, `{"anthropic/maxResultSizeChars":-1}`: 0,
	} {
		tool := Tool{Meta: []byte(meta)}
		if got := tool.MaxResultSize(); got != want {
			t.Errorf("%s: %d", meta, got)
		}
	}
}
