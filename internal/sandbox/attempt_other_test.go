//go:build !linux || !(amd64 || arm64)

package sandbox

func attempt(string, []string) int { return 1 }
