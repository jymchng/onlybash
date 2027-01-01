package main

import (
	"context"
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// skillsHere are the skills and commands of the folder wd, without those of
// plugins, and what is wrong with those left out or read only in part.
func skillsHere(wd string) ([]skills.Skill, []error) {
	found, problems := skills.Discover(config.SkillRoots(wd))
	if err := config.SkillsWaiting(context.Background(), wd); err != nil {
		problems = append(problems, err)
	}
	return found, problems
}

// printSkills is the part of `onlybash doctor` about them.
func printSkills(w io.Writer, wd string) (issues []string) {
	found, problems := skills.Discover(config.SkillRoots(wd))
	waiting := config.SkillsWaiting(context.Background(), wd)
	if len(found)+len(problems) == 0 && waiting == nil {
		return nil
	}
	fmt.Fprintf(w, "\nSkills\n- %d found, %d to correct\n", len(found), len(problems))
	if waiting != nil { // no issue: that is the person's decision
		fmt.Fprintf(w, "- %s\n", termtext.Printable(waiting.Error()))
	}
	for _, p := range problems {
		issues = append(issues, termtext.Printable(p.Error())) // it has file names of the project
	}
	return issues
}
