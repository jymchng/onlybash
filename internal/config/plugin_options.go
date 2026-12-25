package config

import (
	"context"
	"maps"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/plugins"
)

// Plugin options, as in Claude Code: the values a plugin asks for with
// userConfig. Plain ones are pluginConfigs in the user's settings, sensitive
// ones a file only the user can read (plugins.Store.Secrets). A project's
// settings never count: the values go into commands and addresses.

// PluginConfig is one plugin's entry in pluginConfigs.
type PluginConfig struct {
	Options map[string]any `json:"options,omitempty"`
}

// PluginOption is one option in a list.
type PluginOption struct {
	Name string `json:"name"`
	// Value is for a person to read; a sensitive one is not in it.
	Value string `json:"value"`
	// Set says that it was given, and is not the plugin's default.
	Set     bool `json:"set"`
	Missing bool `json:"missing,omitempty"`
}

// pluginValues are the saved values of a plugin. The managed settings count
// most.
func pluginValues(id string) (map[string]any, error) {
	out := map[string]any{}
	user, err := readSettings(SettingsPath())
	if err == nil {
		maps.Copy(out, user.PluginConfigs[id].Options)
	}
	secret, serr := PluginStore().Secrets(id)
	maps.Copy(out, secret)
	managed, merr := readSettings(ManagedSettingsPath())
	if merr == nil {
		maps.Copy(out, managed.PluginConfigs[id].Options)
	}
	for _, e := range []error{serr, merr} {
		if err == nil {
			err = e
		}
	}
	return out, err
}

// PluginOptions are the options of an installed plugin with their values.
func PluginOptions(id string) ([]plugins.Option, error) {
	store := PluginStore()
	st, err := store.State()
	if err != nil {
		return nil, err
	}
	r, ok := st.Plugins[id]
	if !ok {
		return nil, errs.Errorf("%s is not installed", plugins.Clean(id))
	}
	p, err := store.Load(id, r, "", pluginValues)
	if err != nil {
		return nil, err
	}
	return p.Options, nil
}

// SetPluginOptions saves values a person gave for the options of a plugin,
// each checked before (Option.Parse); nil goes back to the default.
func SetPluginOptions(ctx context.Context, id string, options []plugins.Option, values map[string]any) error {
	managed, err := readSettings(ManagedSettingsPath())
	if err != nil {
		return err
	}
	plain, secret := map[string]any{}, map[string]any{}
	for _, o := range options {
		v, given := values[o.Key]
		if !given {
			continue
		}
		if _, fixed := managed.PluginConfigs[id].Options[o.Key]; fixed {
			return errs.Errorf("your administrator set the option %s", o.Key)
		}
		if o.Sensitive {
			secret[o.Key] = v
			plain[o.Key] = nil // one written there by hand
		} else {
			plain[o.Key] = v
		}
	}
	if len(secret) > 0 {
		if err := PluginStore().SetSecrets(ctx, id, secret); err != nil {
			return err
		}
	}
	if len(plain) == 0 {
		return nil
	}
	return editPluginConfig(id, plain)
}

// editPluginConfig changes pluginConfigs in the user's settings; with nil
// the plugin's entry goes.
func editPluginConfig(id string, values map[string]any) error {
	user, err := readSettings(SettingsPath())
	if err != nil {
		return err
	}
	if _, has := user.PluginConfigs[id]; !has && !hasValue(values) {
		return nil
	}
	return editSettingsAt(SettingsPath(), "pluginConfigs", func(raw map[string]any) {
		all, _ := raw["pluginConfigs"].(map[string]any)
		if all == nil {
			all = map[string]any{}
		}
		one, _ := all[id].(map[string]any)
		if one == nil {
			one = map[string]any{}
		}
		options, _ := one["options"].(map[string]any)
		if options == nil {
			options = map[string]any{}
		}
		for k, v := range values {
			if v == nil {
				delete(options, k)
			} else {
				options[k] = v
			}
		}
		if one["options"] = options; len(options) == 0 {
			delete(one, "options")
		}
		if all[id] = one; values == nil || len(one) == 0 {
			delete(all, id)
		}
		if raw["pluginConfigs"] = all; len(all) == 0 {
			delete(raw, "pluginConfigs")
		}
	})
}

func hasValue(m map[string]any) bool {
	for _, v := range m {
		if v != nil {
			return true
		}
	}
	return false
}

func forgetPluginOptions(ctx context.Context, id string) error {
	if err := PluginStore().SetSecrets(ctx, id, nil); err != nil {
		return err
	}
	return editPluginConfig(id, nil)
}

// PreparePlugins fetches a plugin and what it needs, for one decision.
func PreparePlugins(ctx context.Context, arg, dir string) (*plugins.Bundle, error) {
	store := PluginStore()
	set, err := readPluginSettings(dir)
	if err != nil {
		return nil, err
	}
	st, err := store.State()
	if err != nil {
		return nil, err
	}
	return store.PrepareAll(ctx, arg, dir, func(id string) bool {
		on, _ := set.enabled(id, st.Plugins[id])
		return on
	})
}

// InstallPlugins installs what a person just approved in one scope: first
// what the plugin needs, then the plugin. values are the options they gave,
// by plugin id.
func InstallPlugins(ctx context.Context, b *plugins.Bundle, scope, projectDir string, values map[string]map[string]any) error {
	defer b.Discard()
	if _, _, err := pluginScopeFile(scope, projectDir); err != nil {
		return err
	}
	for _, id := range b.Off {
		if err := SetPluginEnabled(ctx, projectDir, scope, id, true); err != nil {
			return err
		}
	}
	for i := len(b.Plugins) - 1; i >= 0; i-- {
		g := b.Plugins[i]
		if err := installPlugin(ctx, g, scope, projectDir, i > 0 || !g.DefaultOff); err != nil {
			return errs.Errorf("%s: %w", g.ID, err)
		}
		if err := SetPluginOptions(ctx, g.ID, g.Plugin.Options, values[g.ID]); err != nil {
			return errs.Errorf("%s is installed, but its options are not saved: %w", g.ID, err)
		}
	}
	return nil
}

// OpenOptions are the options to ask for at an installation: those nobody
// gave a value yet.
func OpenOptions(g *plugins.Staged) (out []plugins.Option) {
	saved, _ := pluginValues(g.ID)
	for _, o := range g.Plugin.Options {
		if _, has := saved[o.Key]; !has {
			out = append(out, o)
		}
	}
	return out
}
