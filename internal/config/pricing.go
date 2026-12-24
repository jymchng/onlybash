package config

import (
	"fmt"
	"sort"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// PriceSettings is one model's price in USD per million tokens.
type PriceSettings struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead,omitempty"`
	CacheWrite float64 `json:"cacheWrite,omitempty"`
	// Peak is for providers that charge other rates at some hours.
	Peak *PeakSettings `json:"peak,omitempty"`
}

// PeakSettings is the rates inside Windows. A rate left out keeps the
// normal one.
type PeakSettings struct {
	Input      *float64 `json:"input,omitempty"`
	Output     *float64 `json:"output,omitempty"`
	CacheRead  *float64 `json:"cacheRead,omitempty"`
	CacheWrite *float64 `json:"cacheWrite,omitempty"`
	// TZ is "UTC" (default) or a fixed offset such as "+08:00".
	TZ      string               `json:"tz,omitempty"`
	Windows []PeakWindowSettings `json:"windows"`
	// Holidays are dates (YYYY-MM-DD, in TZ) without a peak.
	Holidays []string `json:"holidays,omitempty"`
}

// PeakWindowSettings is one span of the day: From is inclusive, To exclusive.
type PeakWindowSettings struct {
	// Days is a day, a range or a comma list ("mon-fri"); empty is every day.
	Days string `json:"days,omitempty"`
	From string `json:"from"`
	To   string `json:"to"`
}

// pricing converts the entry, or says what is wrong with it: each error
// starts with the key inside the entry (".peak.tz: ...").
func (p PriceSettings) pricing() (model.Pricing, []error) {
	var found []error
	bad := func(key, format string, args ...any) {
		found = append(found, errs.Errorf("%s: %s", key, fmt.Sprintf(format, args...)))
	}
	rate := func(key string, v float64) float64 {
		if v < 0 {
			bad(key, "%v is not valid (want 0 or more USD per million tokens)", v)
		}
		return v
	}
	out := model.Pricing{
		InputPerMTok:      rate(".input", p.Input),
		OutputPerMTok:     rate(".output", p.Output),
		CacheReadPerMTok:  rate(".cacheRead", p.CacheRead),
		CacheWritePerMTok: rate(".cacheWrite", p.CacheWrite),
		Known:             true,
	}
	if p.Peak == nil {
		return out, found
	}
	peakRate := func(key string, v *float64, normal float64) float64 {
		if v == nil {
			return normal
		}
		return rate(".peak"+key, *v)
	}
	peak := &model.PeakPricing{
		Input:      peakRate(".input", p.Peak.Input, p.Input),
		Output:     peakRate(".output", p.Peak.Output, p.Output),
		CacheRead:  peakRate(".cacheRead", p.Peak.CacheRead, p.CacheRead),
		CacheWrite: peakRate(".cacheWrite", p.Peak.CacheWrite, p.CacheWrite),
		Holidays:   map[string]bool{},
	}
	var err error
	if peak.Location, err = model.ParsePeakZone(p.Peak.TZ); err != nil {
		bad(".peak.tz", "%v", err)
	}
	if len(p.Peak.Windows) == 0 {
		bad(".peak.windows", "at least one window is needed")
	}
	for i, w := range p.Peak.Windows {
		key := fmt.Sprintf(".peak.windows[%d]", i)
		days, derr := model.ParsePeakDays(w.Days)
		if derr != nil {
			bad(key+".days", "%v", derr)
		}
		from, ferr := model.ParsePeakTime(w.From)
		if ferr != nil {
			bad(key+".from", "%v", ferr)
		}
		to, terr := model.ParsePeakTime(w.To)
		if terr != nil {
			bad(key+".to", "%v", terr)
		}
		if ferr == nil && terr == nil && from >= to {
			bad(key, "from %s is not before to %s (a window may not cross midnight; write two)", w.From, w.To)
		}
		peak.Windows = append(peak.Windows, model.PeakWindow{Days: days, From: from, To: to})
	}
	for i, h := range p.Peak.Holidays {
		if _, err := time.Parse(time.DateOnly, h); err != nil {
			bad(fmt.Sprintf(".peak.holidays[%d]", i), "%q is not a date (want YYYY-MM-DD)", h)
		}
		peak.Holidays[h] = true
	}
	out.Peak = peak
	return out, found
}

// checkPrices reports the entries of a modelPricing table that cannot work.
func checkPrices(key string, table map[string]PriceSettings) []error {
	ids := make([]string, 0, len(table))
	for id := range table {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []error
	for _, id := range ids {
		_, found := table[id].pricing()
		for _, e := range found {
			out = append(out, errs.Errorf("%s.%s%w", key, id, e))
		}
	}
	return out
}

// PricingFor is Settings.PricingFor, for the default provider when none is
// named.
func (c *Config) PricingFor(provider, modelID string) (model.Pricing, bool) {
	return c.Settings().PricingFor(firstNonEmpty(provider, c.Provider), modelID)
}

// PricingFor is a model's price from settings: the provider's own
// modelPricing, then the top-level table. ok is false when settings do not
// price it (the provider's /models list may; see the server's catalog). An
// entry that is not valid is found but has no known price: guessing one
// could make a run silently cheap.
func (st *Settings) PricingFor(provider, modelID string) (model.Pricing, bool) {
	var tables []map[string]PriceSettings
	if _, ps, ok := st.LookupProvider(provider); ok {
		tables = append(tables, ps.ModelPricing)
	}
	tables = append(tables, st.ModelPricing)
	for _, t := range tables {
		if p, ok := t[modelID]; ok {
			price, errs := p.pricing()
			if len(errs) > 0 {
				return model.Pricing{}, true
			}
			return price, true
		}
	}
	return model.Pricing{}, false
}

// RepeatCallNotice is the settings' repeatCallNotice: the counts of identical
// tool calls in a row at which the result says so. Empty (the default) is
// off.
func RepeatCallNotice(flag ...*Settings) []int {
	st, err := LoadSettings(flag...)
	if err != nil {
		return nil
	}
	return st.RepeatCallNotice
}
