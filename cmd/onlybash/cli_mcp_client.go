package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
)

// mcpClientFlags are those of mcp add for a client that the person registered
// with the server.
type mcpClientFlags struct {
	id     string
	secret bool
	port   int
}

// apply puts the flags into cfg and returns the client secret, if one was
// asked for.
func (f *mcpClientFlags) apply(name string, cfg *mcp.ServerConfig, stdout io.Writer) (secret string, err error) {
	if *f == (mcpClientFlags{}) {
		return "", nil
	}
	if t := cfg.Transport(); t != mcp.TypeHTTP && t != mcp.TypeSSE {
		return "", errors.New("--client-id, --client-secret and --callback-port are for servers with a URL, http or sse")
	}
	var o mcp.OAuthConfig
	if cfg.OAuth != nil {
		o = *cfg.OAuth
	}
	if f.id != "" {
		o.ClientID = f.id
	}
	if f.port != 0 {
		o.CallbackPort = f.port
	} else if v := os.Getenv("MCP_OAUTH_CALLBACK_PORT"); v != "" && o.CallbackPort == 0 && o.ClientID != "" {
		port, err := strconv.ParseUint(v, 10, 16)
		if err != nil || port == 0 {
			return "", errs.Errorf("MCP_OAUTH_CALLBACK_PORT wants a port from 1 to 65535, got %q", v)
		}
		o.CallbackPort = int(port)
	}
	cfg.OAuth, cfg.Auth = &o, "oauth"
	if !f.secret {
		return "", nil
	}
	if o.ClientID == "" {
		return "", errors.New("--client-secret needs the client's id: --client-id ID, or \"oauth\": {\"clientId\": \"ID\"} in the JSON")
	}
	if secret = strings.TrimSpace(os.Getenv("MCP_CLIENT_SECRET")); secret == "" {
		if secret, err = readSecret(fmt.Sprintf("Client secret for %s: ", name), stdout); err != nil {
			return "", err
		}
	}
	if secret == "" {
		return "", errors.New("no client secret given")
	}
	return secret, nil
}

// secretInJSON reports whether an entry carries a client secret, which would
// be lost without a word.
func secretInJSON(text []byte) bool {
	var entry struct {
		OAuth map[string]any `json:"oauth"`
	}
	_ = json.Unmarshal(text, &entry)
	for k := range entry.OAuth {
		if strings.EqualFold(strings.ReplaceAll(k, "_", ""), "clientSecret") {
			return true
		}
	}
	return false
}

// keepClientSecret stores the secret of a server that was just added; without
// one, an earlier secret for the same client goes.
func keepClientSecret(name string, cfg *mcp.ServerConfig, secret string, stdout, stderr io.Writer) int {
	if err := mcp.StoreClientSecret(config.Home(), name, cfg, secret); err != nil {
		fmt.Fprintf(stderr, "onlybash mcp: %q is added, but the client secrets could not be written: %v\n", name, err)
		return exitError
	}
	if secret != "" {
		fmt.Fprintf(stdout, "Its client secret is stored with the sign-ins, not in the settings. Sign in: onlybash mcp login %s\n", name)
	}
	return exitOK
}
