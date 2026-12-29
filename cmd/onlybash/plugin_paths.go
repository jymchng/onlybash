package main

import (
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/plugins"
)

// pluginList is --plugin-dir: the folders of the plugins that were named.
type pluginList []string

func (l *pluginList) String() string { return strings.Join(*l, " ") }

func (l *pluginList) Set(v string) error {
	abs, err := filepath.Abs(v)
	if err != nil {
		return err
	}
	dirs, err := plugins.SessionDirs(abs, filepath.Join(config.PluginStore().Root, "zips"))
	if err != nil {
		return err
	}
	*l = append(*l, dirs...)
	return nil
}
