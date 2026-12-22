package config

import (
	"strings"
	"testing"
	"time"
)

// S56-6: a bad entry is named by config check and has no known price.
func TestPeakPriceSettings(t *testing.T) {
	const window = `"windows":[{"days":"mon-fri","from":"01:00","to":"04:00"}]`
	for _, c := range []struct{ entry, want string }{
		{`{"input":1,"output":2,"peak":{"input":4,` + window + `}}`, ""},
		{`{"input":1,"output":2,"peak":{"tz":"+08:00","windows":[{"from":"22:00","to":"24:00"}],"holidays":["2027-01-01"]}}`, ""},
		{`{"input":0,"output":0}`, ""},
		{`{"input":-1,"output":2}`, "modelPricing.a.b.input"},
		{`{"input":1,"output":2,"peak":{"input":4}}`, "modelPricing.a.b.peak.windows"},
		{`{"input":1,"output":2,"peak":{"output":-4,` + window + `}}`, "modelPricing.a.b.peak.output"},
		{`{"input":1,"output":2,"peak":{"tz":"Asia/Shanghai",` + window + `}}`, "modelPricing.a.b.peak.tz"},
		{`{"input":1,"output":2,"peak":{"tz":"+8",` + window + `}}`, "modelPricing.a.b.peak.tz"},
		{`{"input":1,"output":2,"peak":{` + window + `,"holidays":["1 Jan"]}}`, "modelPricing.a.b.peak.holidays[0]"},
		{`{"input":1,"output":2,"peak":{"windows":[{"days":"weekdays","from":"01:00","to":"04:00"}]}}`, "modelPricing.a.b.peak.windows[0].days"},
		{`{"input":1,"output":2,"peak":{"windows":[{"from":"1:00","to":"04:00"}]}}`, "modelPricing.a.b.peak.windows[0].from"},
		{`{"input":1,"output":2,"peak":{"windows":[{"from":"01:00","to":"24:01"}]}}`, "modelPricing.a.b.peak.windows[0].to"},
		{`{"input":1,"output":2,"peak":{"windows":[{"from":"22:00","to":"02:00"}]}}`, "modelPricing.a.b.peak.windows[0]"},
	} {
		for _, provider := range []bool{false, true} {
			doc, want := `{"modelPricing":{"a.b":`+c.entry+`}}`, c.want
			if provider {
				doc = `{"providers":{"gw":{"api":"openai","modelPricing":{"a.b":` + c.entry + `}}}}`
				if want != "" {
					want = "providers.gw." + want
				}
			}
			var s Settings
			if err := decodeSettings([]byte(doc), &s); err != nil {
				t.Fatalf("%s: %v", doc, err)
			}
			errs := s.Check()
			if want == "" && len(errs) > 0 || want != "" && (len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), want+": ")) {
				t.Errorf("%s: %v, want %q", doc, errs, want)
			}
			cfg := &Config{Provider: "gw", settings: &s}
			p, ok := cfg.PricingFor("gw", "a.b")
			if !ok || p.HasPrice() != (want == "") {
				t.Errorf("%s: price %+v found %v", doc, p, ok)
			}
		}
	}
}

// Rates left out of peak keep the normal ones.
func TestPartialPeak(t *testing.T) {
	var s Settings
	if err := decodeSettings([]byte(`{"modelPricing":{"m":{"input":1,"output":2,"cacheRead":0.5,"peak":{"input":4,"windows":[{"from":"01:00","to":"04:00"}]}}}}`), &s); err != nil {
		t.Fatal(err)
	}
	p, _ := (&Config{settings: &s}).PricingFor("", "m")
	at := p.At(time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC))
	if at.InputPerMTok != 4 || at.OutputPerMTok != 2 || at.CacheReadPerMTok != 0.5 {
		t.Fatalf("%+v", at)
	}
}

func TestRepeatCallNoticeSetting(t *testing.T) {
	var s, off Settings
	if err := decodeSettings([]byte(`{"repeatCallNotice":[3,1]}`), &s); err != nil {
		t.Fatal(err)
	}
	if errs := s.Check(); len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), "repeatCallNotice:") {
		t.Fatalf("%v", errs)
	}
	if err := decodeSettings([]byte(`{"repeatCallNotice":[]}`), &off); err != nil {
		t.Fatal(err)
	}
	s.merge(&off)
	if len(s.RepeatCallNotice) != 0 {
		t.Fatal("an empty list in a higher file must turn it off")
	}
}
