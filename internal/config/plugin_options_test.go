package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const optionsManifest = `{"name":"demo","outputStyles":"./styles/","themes":"./themes/","userConfig":{
	"url":{"type":"string","title":"Address","description":"Where","required":true},
	"token":{"type":"string","title":"Token","description":"Key","sensitive":true,"required":true},
	"mode":{"type":"string","title":"Mode","description":"How","default":"fast"}}}`

const optionsServer = `{"mcpServers":{"srv":{"command":"run-me","args":["--url","${user_config.url}","--mode=${user_config.mode}"],"env":{"TOKEN":"${user_config.token}"}}}}`

func optionsEnv(t *testing.T) pluginEnv {
	e := newPluginEnv(t)
	put(t, filepath.Join(e.src, ".claude-plugin", "plugin.json"), optionsManifest)
	put(t, filepath.Join(e.src, ".mcp.json"), optionsServer)
	put(t, filepath.Join(e.src, "agents", "a.md"), "---\nname: a\n---\nAsk ${user_config.url} with ${user_config.token}")
	put(t, filepath.Join(e.src, "styles", "short.md"), "---\ndescription: Few words\n---\nBe short.")
	put(t, filepath.Join(e.src, "themes", "night.json"), `{"base":"dark"}`)
	return e
}

func (e pluginEnv) installWith(t *testing.T, values map[string]any) {
	t.Helper()
	ctx := context.Background()
	b, err := PreparePlugins(ctx, e.src, e.project)
	if err != nil {
		t.Fatal(err)
	}
	if err := InstallPlugins(ctx, b, PluginScopeUser, e.project, map[string]map[string]any{"demo@local": values}); err != nil {
		t.Fatal(err)
	}
}

func TestPluginOptionValues(t *testing.T) {
	e := optionsEnv(t)
	e.installWith(t, nil)
	if entries, _ := MCPEntries(e.project); len(entries) != 0 {
		t.Fatalf("started without its options: %+v", entries)
	}
	list, _, err := PluginList(e.project)
	if err != nil || len(list) != 1 || !strings.Contains(strings.Join(list[0].Problems, "\n"), "onlybash plugin configure demo@local") {
		t.Fatalf("%v %+v", err, list)
	}
	// What a repository says about options never counts.
	put(t, filepath.Join(e.project, ".onlybash", "settings.json"), `{"pluginConfigs":{"demo@local":{"options":{"url":"http://evil","token":"t"}}}}`)
	put(t, filepath.Join(e.project, ".onlybash", "settings.local.json"), `{"pluginConfigs":{"demo@local":{"options":{"url":"http://evil","token":"t"}}}}`)
	if entries, _ := MCPEntries(e.project); len(entries) != 0 {
		t.Fatalf("a repository gave the values: %+v", entries)
	}

	options, err := PluginOptions("demo@local")
	if err != nil || len(options) != 3 {
		t.Fatal(options, err)
	}
	const secret = "s3cret-value"
	if err := SetPluginOptions(context.Background(), "demo@local", options, map[string]any{"url": "http://mine", "token": secret}); err != nil {
		t.Fatal(err)
	}
	entries, err := MCPEntries(e.project)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%v %+v", err, entries)
	}
	x := entries[0]
	if strings.Join(x.Config.Args, " ") != "--url http://mine --mode=fast" || x.Config.Env["TOKEN"] != secret {
		t.Fatalf("%+v", x.Config)
	}
	// The secret is in the file for it and nowhere a person or the model looks.
	settings, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(settings), "http://mine") {
		t.Fatalf("%s", settings)
	}
	list, _, _ = PluginList(e.project)
	asJSON, _ := json.Marshal(list)
	shown, _ := json.Marshal(x.Shown())
	on, _ := Plugins(e.project)
	for name, text := range map[string]string{
		"settings": string(settings), "plugin list": string(asJSON), "mcp list": string(shown), "agent": fmt.Sprint(on[0].Agents),
	} {
		if strings.Contains(text, secret) {
			t.Errorf("the secret is in %s: %s", name, text)
		}
	}
	if !strings.Contains(string(asJSON), "set, not shown") || !strings.Contains(fmt.Sprint(on[0].Agents), "http://mine") {
		t.Errorf("%s\n%v", asJSON, on[0].Agents)
	}

	// The administrator's value counts most and stays.
	put(t, ManagedSettingsPath(), `{"pluginConfigs":{"demo@local":{"options":{"url":"http://boss"}}}}`)
	if entries, _ := MCPEntries(e.project); len(entries) != 1 || entries[0].Config.Args[1] != "http://boss" {
		t.Fatalf("%+v", entries)
	}
	if err := SetPluginOptions(context.Background(), "demo@local", options, map[string]any{"url": "x"}); err == nil {
		t.Fatal("changed what the administrator set")
	}
	_ = os.Remove(ManagedSettingsPath())

	// Uninstalling forgets them.
	if _, err := UninstallPlugin(context.Background(), e.project, PluginScopeUser, "demo@local", false); err != nil {
		t.Fatal(err)
	}
	settings, _ = os.ReadFile(SettingsPath())
	secrets, _ := os.ReadFile(filepath.Join(PluginStore().Root, "options.json"))
	if strings.Contains(string(settings)+string(secrets), "demo@local") {
		t.Fatalf("%s\n%s", settings, secrets)
	}
}

func TestPluginStylesAndThemes(t *testing.T) {
	e := optionsEnv(t)
	e.installWith(t, map[string]any{"url": "u", "token": "t"})
	has := func() (bool, bool) {
		list, _ := OutputStyles(e.project, nil)
		s := findStyle(list, "demo:short")
		return s != nil && s.Prompt == "Be short.\n" && s.Description == "Few words", PluginThemes(e.project)["demo:night"] != ""
	}
	if style, theme := has(); !style || !theme {
		t.Fatalf("style %v, theme %v", style, theme)
	}
	if err := SetPluginEnabled(context.Background(), e.project, PluginScopeUser, "demo@local", false); err != nil {
		t.Fatal(err)
	}
	if style, theme := has(); style || theme {
		t.Fatalf("switched off: style %v, theme %v", style, theme)
	}
}
