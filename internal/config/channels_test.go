package config

import (
	"slices"
	"strings"
	"testing"
)

func TestChannels(t *testing.T) {
	got, err := Channels([]string{"plugin:chat@team server:hook", "server:b"})
	if err != nil || !slices.Equal(got, []string{"plugin:chat@team", "server:hook", "server:b"}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"chat", "plugin:chat", "server:"} {
		if _, err := Channels([]string{bad}); err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
	for managed, want := range map[string]string{
		`{}`:                        "",
		`{"channelsEnabled":false}`: "channelsEnabled",
		`{"allowedChannelPlugins":[{"marketplace":"team","plugin":"chat"}]}`: "",
		`{"allowedChannelPlugins":[]}`:                                       "allowedChannelPlugins",
		`{broken`:                                                            "cannot be read",
	} {
		limitsHome(t, `{}`, "", managed)
		if why := ChannelRefused("plugin:chat@team"); (why == "") != (want == "") || !strings.Contains(why, want) {
			t.Errorf("%s: %q", managed, why)
		}
	}
	limitsHome(t, `{}`, "", `{"allowedChannelPlugins":[{"marketplace":"team","plugin":"chat"}]}`)
	if ChannelRefused("server:hook") == "" {
		t.Error("a server is not on the administrator's list")
	}
}
