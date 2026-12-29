package main

import (
	"strings"

	"github.com/jymchng/onlybash/internal/config"
)

// channelList is --channels.
type channelList []string

func (l *channelList) String() string { return strings.Join(*l, " ") }

func (l *channelList) Set(v string) error {
	names, err := config.Channels([]string{v})
	*l = append(*l, names...)
	return err
}
