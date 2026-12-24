package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
)

// withFile is the text of a prompt option and of its -file form: the file's
// first and a blank line between them, as in Claude Code.
func withFile(option, path, text string) (string, error) {
	if path == "" {
		return text, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errs.Errorf("--%s-file: %w", option, err)
	}
	if text == "" {
		return string(data), nil
	}
	return strings.TrimRight(string(data), "\r\n") + "\n\n" + text, nil
}

// maxAgentProblems is how many problems of --agents are listed, as in Claude Code.
const maxAgentProblems = 20

// agentsFlag reads --agents: a JSON object or, with files, the path of one.
// notes are the fields without effect.
func agentsFlag(value string, files bool) (raw string, notes []string, err error) {
	raw = strings.TrimSpace(value)
	if raw == "" {
		return "", nil, nil
	}
	if raw[0] != '{' && !json.Valid([]byte(raw)) {
		if !files {
			return "", nil, errors.New("--agents takes a JSON object, or a file path only with --print (-p)")
		}
		data, err := os.ReadFile(value)
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, errs.Errorf("--agents file not found: %s", value)
		}
		if err != nil {
			return "", nil, errs.Errorf("--agents: %w", err)
		}
		raw = string(data)
	}
	set := agentdefs.ParseJSON(raw)
	if n := len(set.Problems); n > 0 {
		var b strings.Builder
		for i, p := range set.Problems {
			if i == maxAgentProblems {
				fmt.Fprintf(&b, "\n…and %d more", n-i)
				break
			}
			b.WriteString("\n")
			if p.Name != "" {
				b.WriteString(p.Name + ": ")
			}
			b.WriteString(p.Error)
		}
		return "", nil, errors.New("invalid --agents configuration:" + b.String())
	}
	for _, d := range set.Definitions {
		for _, w := range d.Warnings {
			notes = append(notes, "--agents: "+d.Name+": "+w)
		}
	}
	return raw, notes, nil
}

// autoCompactFlag puts --autocompact into the settings of this conversation.
func autoCompactFlag(value string, s *config.Settings) error {
	n := config.DefaultAutoCompactTokens
	if v := strings.ToLower(strings.TrimSpace(value)); v != "auto" {
		var err error
		if n, err = config.ParseTokens(v); err == nil && n >= 100 && n <= 1000 && !strings.HasSuffix(v, "k") {
			n *= 1000 // 200 is 200k, as in Claude Code
		}
		if err != nil || n < 1000 {
			return errs.Errorf("--autocompact must be auto or a number of tokens such as 200000, 200k or 1m, not %q", value)
		}
	}
	on := true
	s.AutoCompact, s.AutoCompactTokens = &on, n
	return nil
}
