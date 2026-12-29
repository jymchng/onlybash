package main

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

// authEntry is a provider that has a credential.
type authEntry struct {
	Name   string `json:"name"`
	Method string `json:"authMethod"` // oauth, api_key or api_key_helper
	// Key is masked.
	Key     string     `json:"key,omitempty"`
	Email   string     `json:"email,omitempty"`
	Plan    string     `json:"subscriptionType,omitempty"`
	Expires *time.Time `json:"tokenExpiresAt,omitempty"`
	Source  string     `json:"source"`
}

func (e *authEntry) words() string {
	switch e.Method {
	case "oauth":
		said := "ChatGPT session"
		if e.Email != "" {
			said += " · " + e.Email
		}
		if e.Plan != "" {
			said += " · " + e.Plan
		}
		if e.Expires != nil && time.Now().After(*e.Expires) {
			said += " · token expired (refreshes on use)"
		}
		return said
	case "api_key_helper":
		return "apiKeyHelper"
	}
	return "key " + e.Key
}

// authEntries are the credentials there are: stored ones, then those of the
// environment and the settings.
func authEntries(cfg *config.Config) ([]*authEntry, error) {
	store := auth.NewStore(config.Home())
	creds, names, err := store.List()
	if err != nil {
		return nil, err
	}
	out, seen := []*authEntry{}, map[string]bool{}
	add := func(e authEntry) { out, seen[e.Name] = append(out, &e), true }
	for _, n := range names {
		c := creds[n]
		e := authEntry{Name: n, Method: "api_key", Source: store.Path()}
		if c.Type == "oauth" {
			e.Method, e.Email, e.Plan = "oauth", c.Email, c.Plan
			if !c.ExpiresAt.IsZero() {
				e.Expires = &c.ExpiresAt
			}
		} else {
			e.Key = auth.Mask(c.Key)
		}
		add(e)
	}
	if cfg == nil {
		return out, nil
	}
	for _, name := range cfg.ProviderNames() {
		if seen[name] {
			continue
		}
		_, ps, _ := cfg.LookupProvider(name)
		for _, k := range ps.APIKeyEnv {
			if v := os.Getenv(k); v != "" {
				add(authEntry{Name: name, Method: "api_key", Key: auth.Mask(v), Source: "$" + k})
				break
			}
		}
		if !seen[name] && ps.APIKey != "" {
			add(authEntry{Name: name, Method: "api_key", Key: auth.Mask(ps.APIKey), Source: "settings.json"})
		}
		if !seen[name] && ps.APIKeyHelper != "" {
			add(authEntry{Name: name, Method: "api_key_helper", Source: "settings.json"})
		}
	}
	return out, nil
}

// authStatus runs `onlybash auth status`: JSON, as Claude Code's, or the table
// with --text or as `auth list`. It fails when the provider in use cannot be.
func authStatus(name string, args []string, stdout, stderr io.Writer) int {
	text := name == "list"
	switch {
	case wantsHelp(args):
		fmt.Fprintln(stdout, authUsage)
		return exitOK
	case name == "status" && len(args) == 1 && (args[0] == "--text" || args[0] == "--json"):
		text = args[0] == "--text"
	case len(args) > 0:
		return usageError(stderr, "auth %s takes no name, and no option but --text for status\n\n%s", name, authUsage)
	}
	if name == "list" {
		return authTable(stdout, stderr)
	}
	cfg := loadedConfig()
	list, err := authEntries(cfg)
	if err != nil {
		return fail(stderr, err)
	}
	said := struct {
		LoggedIn  bool         `json:"loggedIn"`
		Method    string       `json:"authMethod"`
		Provider  string       `json:"provider,omitempty"`
		Problem   string       `json:"problem,omitempty"`
		Folder    string       `json:"configDirectory"`
		Providers []*authEntry `json:"providers"`
	}{Method: "none", Folder: config.Home(), Providers: list}
	if cfg != nil {
		if !cfg.NothingSetUp() {
			said.Provider = cfg.Provider
		}
		said.Problem = cfg.ProviderProblem(cfg.Provider)
		said.LoggedIn = said.Problem == ""
		for _, e := range list {
			if said.LoggedIn && e.Name == cfg.Provider {
				said.Method = e.Method
			}
		}
	}
	if text {
		if code := authTable(stdout, stderr); code != exitOK {
			return code
		}
	} else if err := emitJSON(stdout, said); err != nil {
		return fail(stderr, err)
	}
	if !said.LoggedIn {
		return exitError
	}
	return exitOK
}

// authTable is what a bare `onlybash auth` prints.
func authTable(stdout, stderr io.Writer) int {
	cfg := loadedConfig()
	list, err := authEntries(cfg)
	if err != nil {
		return fail(stderr, err)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "\tPROVIDER\tCREDENTIAL\tSOURCE")
	for _, e := range list {
		mark := " "
		if cfg != nil && e.Name == cfg.Provider {
			mark = "*"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", mark, e.Name, e.words(), e.Source)
	}
	_ = tw.Flush()
	if len(list) == 0 {
		fmt.Fprintln(stdout, "\nNo credentials yet. Try: onlybash auth login codex   or   onlybash auth login anthropic")
	}
	return exitOK
}
