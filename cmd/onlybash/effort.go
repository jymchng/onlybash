package main

import "github.com/jymchng/onlybash/internal/model"

// readEffort is the level that a flag or a variable names, else what is wrong
// with the word.
func readEffort(word string) (level, problem string) {
	if level, _ = model.ReadEffort(word); level == "" {
		problem = model.EffortProblem(word)
	}
	return level, problem
}
