//go:build load && linux

package turns

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var allocRecord = regexp.MustCompile(`^\d+: \d+ \[\d+: (\d+)\] @`)

// allocators is where the daemon allocated most since its start, from a sample
// of its allocations: what to look at when a turn suddenly costs more.
func (d *daemon) allocators() string {
	resp, err := d.client.Get(d.Info + "/debug/pprof/allocs?debug=1")
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err.Error()
	}
	return topAllocators(string(raw), 15)
}

func topAllocators(profile string, n int) string {
	type site struct {
		kB    int
		calls []string
	}
	var sites []*site
	total := 0
	for line := range strings.Lines(profile) {
		if m := allocRecord.FindStringSubmatch(line); m != nil {
			b, _ := strconv.Atoi(m[1])
			sites = append(sites, &site{kB: b >> 10})
			total += b >> 10
			continue
		}
		if f := strings.Fields(line); len(f) >= 4 && f[0] == "#" && strings.HasPrefix(f[1], "0x") && len(sites) > 0 {
			s := sites[len(sites)-1]
			name, _, _ := strings.Cut(f[2][strings.LastIndex(f[2], "/")+1:], "+")
			s.calls = append(s.calls, name)
		}
	}
	slices.SortFunc(sites, func(a, b *site) int { return cmp.Compare(b.kB, a.kB) })
	var out strings.Builder
	fmt.Fprintf(&out, "sampled %d kB in all, most of it here:\n", total)
	for _, s := range sites[:min(n, len(sites))] {
		fmt.Fprintf(&out, "%7d kB  %s\n", s.kB, strings.Join(s.calls[:min(9, len(s.calls))], " < "))
	}
	return out.String()
}
