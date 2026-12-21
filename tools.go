//go:build tools

// Package tools pins dependencies that are not yet imported by every branch
// but are required by the build graph, so `go mod tidy` does not strip them
// while a feature is in flight.
package tools

import (
	_ "github.com/charmbracelet/bubbles/textinput"
	_ "github.com/charmbracelet/bubbletea"
	_ "github.com/charmbracelet/lipgloss"
	_ "github.com/go-chi/chi/v5"
	_ "github.com/nats-io/nats.go"
	_ "gopkg.in/yaml.v3"
)
