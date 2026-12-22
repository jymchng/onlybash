package mcp

import (
	"strings"
	"testing"
)

func TestUnpinned(t *testing.T) {
	for line, want := range map[string]string{
		"npx -y @modelcontextprotocol/server-filesystem .":        "@modelcontextprotocol/server-filesystem",
		"npx -y @modelcontextprotocol/server-filesystem@2025.8.1": "",
		"npx -y pkg@latest":                           "pkg@latest",
		"npx -y pkg@^1.2.3":                           "pkg@^1.2.3",
		"npx pkg@1":                                   "pkg@1",
		"npx pkg@1.2.3-beta.1 --port 1":               "",
		"npx --package=pkg@1.2.3 -- tool":             "",
		"npx -p pkg tool":                             "pkg",
		"npx ./server":                                "",
		"/usr/bin/npx pkg":                            "pkg",
		`C:\node\npx.cmd pkg`:                         "pkg",
		"cmd /c npx -y pkg":                           "pkg",
		"npm exec -- pkg":                             "pkg",
		"pnpm dlx pkg@2.0.0":                          "",
		"uvx my-db-server":                            "my-db-server",
		"uvx my-db-server==1.4":                       "",
		"uvx my-db-server@1.4.0":                      "",
		"uvx my-db-server>=1.4":                       "my-db-server>=1.4",
		"uvx --python 3.12 --from pkg==1.0.0 tool":    "",
		"uvx --with extra --from pkg==1.0.0 tool":     "extra",
		"uvx --with extra==1.0 server":                "server",
		"uv tool run server":                          "server",
		"uvx --from git+https://h/r@main tool":        "git+https://h/r@main",
		"uvx --from git+https://h/r@" + sha + " tool": "",
		"pipx run --spec pkg==1.0 tool":               "",
		"node server.js":                              "",
		"uv run server.py":                            "",
		"npx":                                         "",
		"":                                            "",
	} {
		words := strings.Split(line, " ")
		got := ServerConfig{Command: words[0], Args: words[1:]}.Unpinned()
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

const sha = "0123456789abcdef0123456789abcdef01234567"
