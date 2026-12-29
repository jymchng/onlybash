package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// Dependency is a plugin another one needs.
type Dependency struct {
	Name string `json:"name"`
	// Marketplace is "" for the one of the plugin that needs it.
	Marketplace string `json:"marketplace"`
	// Version is a range such as "~2.1", "" for any.
	Version string `json:"version"`
}

// ID is the dependency's id for a plugin of a marketplace.
func (d Dependency) ID(market string) string {
	if d.Marketplace != "" {
		market = d.Marketplace
	}
	return ID(d.Name, market)
}

// needs reads the dependencies: "name", "name@marketplace" or an object.
func (l *loader) needs(list []json.RawMessage) {
	for _, raw := range list {
		var d Dependency
		var s string
		if json.Unmarshal(raw, &s) == nil {
			d.Name, d.Marketplace, _ = strings.Cut(s, "@")
		} else if json.Unmarshal(raw, &d) != nil {
			l.problem("dependencies: want names or objects")
			continue
		}
		if !ValidName(d.Name) || d.Marketplace != "" && !ValidName(d.Marketplace) {
			l.problem("dependencies: invalid name %q", string(raw))
			continue
		}
		if _, ok := versionFits("0.0.0", d.Version); !ok {
			l.problem("dependencies: %s: cannot read the version range %q", d.Name, d.Version)
			continue
		}
		if !slices.ContainsFunc(l.p.Needs, func(x Dependency) bool { return x.ID("") == d.ID("") }) {
			l.p.Needs = append(l.p.Needs, d)
		}
	}
}

// Bundle is a plugin to install and what it needs, for one decision.
type Bundle struct {
	// Plugins are fetched and wait for the decision, the one asked for first.
	Plugins []*Staged
	// Off are plugins it needs that are installed and switched off.
	Off []string
	// Left are plugins it needs that do not come along, each with the reason.
	Left []string
}

// maxBundle bounds how many plugins one installation can bring.
const maxBundle = 30

// PrepareAll fetches a plugin as Prepare does, and the plugins it needs. on
// tells whether an installed plugin is on where this one is going to be.
func (s Store) PrepareAll(ctx context.Context, arg, cwd string, on func(id string) bool) (_ *Bundle, err error) {
	first, err := s.Prepare(ctx, arg, cwd)
	if err != nil {
		return nil, err
	}
	b := &Bundle{Plugins: []*Staged{first}}
	defer func() {
		if err != nil {
			b.Discard()
		}
	}()
	st, err := s.State()
	if err != nil {
		return nil, err
	}
	_, root, _ := SplitID(first.ID)
	var may []string // other marketplaces the first one lets its plugins use
	if m, merr := s.marketplaceFile(root); root != DirectMarketplace && merr == nil {
		may = m.AllowCross
	}
	seen := map[string]bool{first.ID: true}
	for i := 0; i < len(b.Plugins); i++ {
		g := b.Plugins[i]
		_, own, _ := SplitID(g.ID)
		for _, d := range g.Plugin.Needs {
			id := d.ID(own)
			_, market, _ := SplitID(id)
			r, installed := st.Plugins[id]
			if installed {
				if fits, _ := versionFits(r.Version, d.Version); !fits {
					return nil, errs.Errorf("%s needs %s %s, and %s is installed; update it first", g.ID, id, Clean(d.Version), versionName(r.Version))
				}
			}
			if seen[id] {
				if j := slices.IndexFunc(b.Plugins, func(x *Staged) bool { return x.ID == id }); j >= 0 && !b.Plugins[j].fits(d) {
					return nil, errs.Errorf("%s needs %s %s, and the marketplace has %s", g.ID, id, Clean(d.Version), versionName(b.Plugins[j].Plugin.Version))
				}
				continue
			}
			seen[id] = true
			switch _, known := st.Marketplaces[market]; {
			case installed:
				if !on(id) {
					b.Off = append(b.Off, id)
				}
				continue
			case market == DirectMarketplace:
				b.Left = append(b.Left, d.Name+": it names no marketplace; install it yourself")
				continue
			case market != root && !slices.Contains(may, market):
				b.Left = append(b.Left, id+": the marketplace "+root+" does not allow plugins from "+market+"; install it yourself if you trust it")
				continue
			case !known:
				b.Left = append(b.Left, id+": you have no marketplace "+market)
				continue
			}
			if len(b.Plugins) == maxBundle {
				return nil, errs.Errorf("%s needs more than %d plugins", first.ID, maxBundle-1)
			}
			dep, err := s.Prepare(ctx, id, cwd)
			if err != nil {
				return nil, errs.Errorf("%s needs %s: %w", g.ID, id, err)
			}
			b.Plugins = append(b.Plugins, dep)
			if !dep.fits(d) {
				return nil, errs.Errorf("%s needs %s %s, and the marketplace has %s", g.ID, id, Clean(d.Version), versionName(dep.Plugin.Version))
			}
		}
	}
	return b, nil
}

// Fits reports whether an installed version is what the dependency asks for.
func (d Dependency) Fits(version string) bool {
	ok, _ := versionFits(version, d.Version)
	return ok
}

func (g *Staged) fits(d Dependency) bool {
	ok, _ := versionFits(g.Plugin.Version, d.Version)
	return ok
}

func versionName(v string) string {
	if v == "" {
		return "a version without a number"
	}
	return Clean(v)
}

// Discard removes the fetched copies.
func (b *Bundle) Discard() {
	for _, g := range b.Plugins {
		g.Discard()
	}
}

// Names are all plugins the decision is about.
func (b *Bundle) Names() string {
	var out []string
	for _, g := range b.Plugins {
		out = append(out, g.ID)
	}
	return strings.Join(append(out, b.Off...), ", ")
}

// Text is what to show before asking.
func (b *Bundle) Text() []string { return b.TextIn(asIs) }

// TextIn is Text in another language: see asIs.
func (b *Bundle) TextIn(say func(string) string) []string {
	var out []string
	if n := len(b.Plugins); n > 1 {
		out = append(out, fmt.Sprintf(say("%d plugins, because the first one needs the others: %s"), n, b.Names()), "")
	}
	for i, g := range b.Plugins {
		if i > 0 {
			out = append(out, "", "────", "")
		}
		out = append(out, g.text(say)...)
	}
	if len(b.Off) > 0 {
		out = append(out, "", fmt.Sprintf(say("It needs these, which are installed and get switched on: %s"), strings.Join(b.Off, ", ")))
	}
	for _, l := range b.Left {
		out = append(out, fmt.Sprintf(say("Not installed with it: %s"), say(l)))
	}
	return out
}

// versionFits reports whether a version is in a range as npm writes them:
// "^1.2", "~2.1.0", ">=1.4 <2", "1.x", "1 || 2". ok is false for a range it
// cannot read. A version before a release fits only a range that names one.
func versionFits(version, rng string) (fits, ok bool) {
	v, pre, _, vok := readVersion(version)
	if strings.TrimSpace(rng) == "" {
		return true, true
	}
	for _, alt := range strings.Split(rng, "||") {
		all, named := vok, pre == ""
		words := strings.Fields(alt)
		for i := 0; i < len(words); i++ {
			w := words[i]
			op := w[:len(w)-len(strings.TrimLeft(w, "<>=^~"))]
			if w = w[len(op):]; w == "" && i+1 < len(words) { // ">= 1.2"
				i++
				w = words[i]
			}
			at, atPre, n, good := readVersion(w)
			if !good || !slices.Contains([]string{"", "=", ">", ">=", "<", "<=", "^", "~"}, op) {
				return false, false
			}
			named = named || atPre != "" && at == v
			// The range is low <= v < high, with after for the first version
			// that has not the same first k parts.
			after := func(k int) [3]int {
				if k <= 0 {
					return [3]int{1 << 30}
				}
				var hi [3]int
				copy(hi[:k], at[:k])
				hi[k-1]++
				return hi
			}
			low, high, whole := at, after(n), n == 3
			c := compareVersions(v, pre, at, atPre)
			switch op {
			case "", "=":
				if whole {
					all = all && c == 0
					continue
				}
			case "^":
				k := 1
				for k < n && at[k-1] == 0 {
					k++
				}
				high = after(min(k, n))
			case "~":
				high = after(min(n, 2))
			case ">=":
				high = after(0)
			case ">":
				if whole {
					all = all && c > 0
					continue
				}
				low, high = after(n), after(0)
			case "<":
				all = all && c < 0
				continue
			case "<=":
				if whole {
					all = all && c <= 0
					continue
				}
				low = [3]int{}
			}
			lowPre := ""
			if low == at {
				lowPre = atPre
			}
			all = all && compareVersions(v, pre, low, lowPre) >= 0 && compareVersions(v, pre, high, "") < 0
		}
		fits = fits || all && named
	}
	return fits, true
}

// readVersion reads "1.2.3-beta+build"; n is how many parts are given ("1.x"
// has one, "*" none).
func readVersion(s string) (v [3]int, pre string, n int, ok bool) {
	s, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "v"), "+")
	s, pre, _ = strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return v, pre, 0, false
	}
	for i, p := range parts {
		if p == "x" || p == "X" || p == "*" {
			return v, pre, i, true
		}
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || x >= 1<<30 {
			return v, pre, 0, false
		}
		v[i] = x
	}
	return v, pre, len(parts), true
}

func compareVersions(a [3]int, aPre string, b [3]int, bPre string) int {
	if c := slices.Compare(a[:], b[:]); c != 0 {
		return c
	}
	switch {
	case aPre == bPre:
		return 0
	case aPre == "":
		return 1
	case bPre == "":
		return -1
	}
	x, y := strings.Split(aPre, "."), strings.Split(bPre, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		m, merr := strconv.Atoi(x[i])
		n, nerr := strconv.Atoi(y[i])
		switch {
		case merr == nil && nerr == nil && m != n:
			return slices.Compare([]int{m}, []int{n})
		case (merr == nil) != (nerr == nil):
			if merr == nil {
				return -1 // numbers go before words
			}
			return 1
		case x[i] != y[i] && merr != nil:
			return strings.Compare(x[i], y[i])
		}
	}
	return slices.Compare([]int{len(x)}, []int{len(y)})
}
