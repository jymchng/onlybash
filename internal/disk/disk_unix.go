//go:build !windows

package disk

func isFull(error) bool     { return false }
func isReadOnly(error) bool { return false }
func inUse(error) bool      { return false }
func isShut(error) bool     { return false }
