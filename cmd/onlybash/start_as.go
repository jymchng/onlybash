package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// startAs finds the agent a new conversation runs as: of --agent, else of the
// setting agent.
type startAs struct {
	c        *client.Client
	dir      string
	sources  []string
	flag     *config.Settings
	remote   bool // the settings of this machine are not the server's
	server   string
	set      bool // --agent was given; empty takes the setting's away
	metadata map[string]string
	model    string
	provider string
	mode     core.PermissionMode
}

// resolve returns nil for a conversation without an agent file: there is no
// name, or it is one of the server's own agents.
func (s *startAs) resolve(ctx context.Context) (def *agentdefs.Main, notes []string, err error) {
	name, from := strings.TrimSpace(s.server), ""
	if !s.set && !s.remote {
		name, from = config.MainAgent(s.dir, s.sources, s.flag)
	}
	if name == "" {
		return nil, nil, nil
	}
	id := ""
	var serverErr error
	if from == "" {
		if id, serverErr = resolveAgent(ctx, s.c, name); strings.EqualFold(id, name) {
			return nil, nil, nil
		}
	}
	info, infoErr := s.c.RuntimeInfo(ctx)
	if infoErr != nil {
		return nil, nil, infoErr
	}
	if !slices.Contains(info.Capabilities, api.CapabilityMainAgent) {
		if id != "" {
			return nil, nil, nil
		}
		return nil, nil, errors.New("starting as an agent file needs a newer OnlyBash server than the one that is running: upgrade it, or restart it with: onlybash restart")
	}
	def, fileErr := s.c.MainAgent(ctx, &agentdefs.MainRequest{Name: name, Metadata: s.metadata, Model: s.model, Provider: s.provider, PermissionMode: s.mode})
	var said *client.APIError
	if errors.As(fileErr, &said) {
		fileErr = errors.New(said.Message)
	}
	switch {
	case fileErr == nil && id != "":
		notes = append(notes, "Both an agent file and an agent of the server are called "+name+". The file is used; for the other, name its id: --agent "+id)
	case fileErr != nil && id != "":
		return nil, nil, nil
	case fileErr != nil && from != "":
		return nil, nil, errs.Errorf("the setting agent in %s: %w. To start without it: --agent \"\"", from, fileErr)
	case fileErr != nil:
		if serverErr != nil && !strings.HasSuffix(serverErr.Error(), "not found") { // several have the name
			fileErr = serverErr
		}
		return nil, nil, fileErr
	}
	return def, notes, nil
}
