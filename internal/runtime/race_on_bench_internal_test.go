//go:build race

package runtime

// raceSlowdown scales the time budgets of TestPerformanceBudget* (PRD-007):
// the race detector makes code several times slower.
const raceSlowdown = 10
