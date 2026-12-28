// Package restore ends what package quietterm begins. It imports Bubble Tea, so
// its init runs right after Bubble Tea's, and before main.
package restore

import (
	_ "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/quietterm"
)

func init() { quietterm.Restore() }
