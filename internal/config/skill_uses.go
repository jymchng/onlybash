package config

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/skills"
)

func skillUsesPath() string { return filepath.Join(Home(), "skill-uses.json") }

// SkillUses are the counts of CountSkill, nil when they cannot be read.
func SkillUses() *skills.Uses {
	u := &skills.Uses{}
	raw, err := os.ReadFile(skillUsesPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if json.Unmarshal(raw, u) != nil {
		return &skills.Uses{} // none yet, or a file nobody can read
	}
	return u
}

// CountSkill adds one use of the skill called name.
func CountSkill(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	unlock, err := memory.LockFile(ctx, skillUsesPath()+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	u := SkillUses()
	if u == nil {
		return fs.ErrPermission
	}
	if u.Since.IsZero() {
		u.Since = time.Now().UTC().Truncate(time.Second)
	}
	if u.Count == nil {
		u.Count = map[string]int{}
	}
	u.Count[name]++
	raw, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return disk.Replace(skillUsesPath(), raw, 0o600)
}
