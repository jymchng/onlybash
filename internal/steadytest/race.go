//go:build race

package steadytest

// Race: the test runs with the race detector. sync.Pool then throws away a
// quarter of what is put back, by chance, so how many bytes are allocated
// says little.
const Race = true
