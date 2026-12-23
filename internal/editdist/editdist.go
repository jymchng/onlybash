// Package editdist measures how alike two words are, for "did you mean".
package editdist

import "strings"

// Distance is the optimal-string-alignment (Damerau–Levenshtein)
// distance between a and b.
func Distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}

// Closest returns the known word closest to word: a unique prefix match,
// else the nearest within distance 2 (ties: none).
func Closest(word string, known []string) string {
	if word == "" {
		return ""
	}
	var prefix []string
	for _, k := range known {
		if strings.HasPrefix(k, word) {
			prefix = append(prefix, k)
		}
	}
	if len(prefix) == 1 {
		return prefix[0]
	}
	best, bestD, tie := "", 3, false
	for _, k := range known {
		switch dist := Distance(word, k); {
		case dist < bestD:
			best, bestD, tie = k, dist, false
		case dist == bestD:
			tie = true
		}
	}
	if tie || len([]rune(word)) <= bestD {
		return ""
	}
	return best
}
