package tui

import (
	"runtime"
	"sort"
	"testing"
)

func TestTempViewCost(t *testing.T) {
	for _, gc := range []bool{false, true} {
		for _, blocks := range []int{50, 1000} {
			m := historyModel(plainOpts(), blocks)
			seen := map[[2]uint64]int{}
			prev := runtime.GOMAXPROCS(1)
			for range 600 {
				if gc {
					runtime.GC()
				}
				var a, b runtime.MemStats
				runtime.ReadMemStats(&a)
				_ = m.View()
				runtime.ReadMemStats(&b)
				seen[[2]uint64{b.Mallocs - a.Mallocs, (b.TotalAlloc - a.TotalAlloc) / 256 * 256}]++
			}
			runtime.GOMAXPROCS(prev)
			keys := [][2]uint64{}
			for k := range seen {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return seen[keys[i]] > seen[keys[j]] })
			t.Logf("collected each time %v, %d blocks: %d kinds", gc, blocks, len(keys))
			for _, k := range keys[:min(14, len(keys))] {
				t.Errorf("   %4d times: %d allocs, %d B", seen[k], k[0], k[1])
			}
		}
	}
}

func TestTempBudget(t *testing.T) {
	for range 30 {
		TestPerformanceBudgetView(t)
	}
	t.Error("to see the log")
}
