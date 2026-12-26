package config

import (
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
)

// PluginMarket is a registered marketplace with what it offers.
type PluginMarket struct {
	Name, Source, Description string
	UpdatedAt                 time.Time
	Offers                    []PluginOffer
	Problems                  []string
}

// PluginOffer is a plugin of a marketplace.
type PluginOffer struct {
	ID, Name, Market, Version, Description string
}

// PluginMarkets reads the registered marketplaces from this machine's files.
func PluginMarkets() (out []PluginMarket, err error) {
	store := PluginStore()
	st, err := store.State()
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(st.Marketplaces)) {
		r := st.Marketplaces[name]
		pm := PluginMarket{Name: name, Source: plugins.Clean(r.Source.String()), UpdatedAt: r.UpdatedAt}
		m, err := store.Marketplace(name)
		if err != nil {
			pm.Problems = []string{err.Error()}
			out = append(out, pm)
			continue
		}
		list, problems := m.Entries()
		pm.Description, pm.Problems = plugins.Clean(m.Description), problems
		for _, e := range list {
			pm.Offers = append(pm.Offers, PluginOffer{ID: plugins.ID(e.Name, name), Name: e.Name, Market: name,
				Version: plugins.Clean(e.Version), Description: plugins.Clean(e.Description)})
		}
		sort.Slice(pm.Offers, func(i, j int) bool { return pm.Offers[i].Name < pm.Offers[j].Name })
		out = append(out, pm)
	}
	return out, nil
}

// ResolvePluginOffer completes a bare name to the plugin of the one
// marketplace that offers it. Anything else, a source too, stays as it is.
func ResolvePluginOffer(name string) (string, error) {
	if !plugins.ValidName(name) {
		return name, nil
	}
	markets, err := PluginMarkets()
	if err != nil {
		return "", err
	}
	var hits []string
	for i := range markets {
		for _, o := range markets[i].Offers {
			if o.Name == name {
				hits = append(hits, o.ID)
			}
		}
	}
	switch len(hits) {
	case 0:
		return name, nil
	case 1:
		return hits[0], nil
	}
	return "", errs.Errorf("%q could be any of: %s", name, strings.Join(hits, ", "))
}
