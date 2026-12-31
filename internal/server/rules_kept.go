package server

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The deny and ask rules that hooks made for a conversation are in its folder,
// so a daemon that restarts refuses and asks as much as the one before it
// (card #500), and they go when the conversation is deleted.

func (s *Server) rulesFile(id string) (string, error) {
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return "", errs.Errorf("%q is no conversation's id", id)
	}
	return filepath.Join(s.Config.DataDir, "sessions", id, "rules.json"), nil
}

func (s *Server) loadRules(id string) (rules runtime.StrictRules, err error) {
	path, err := s.rulesFile(id)
	if err != nil {
		return rules, err
	}
	data, err := disk.ReadFile(path)
	if os.IsNotExist(err) {
		return rules, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &rules)
	}
	return rules, err
}

func (s *Server) keepRules(id string, rules runtime.StrictRules) error {
	path, err := s.rulesFile(id)
	if err != nil {
		return err
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return disk.Replace(path, data, 0o600)
}
