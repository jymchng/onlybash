package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// anyValue are the keys that take any text or any number, so that a wrong one
// cannot be told, each group with why.
var anyValue = map[string][]string{
	"a name, a text, a path or an address of the person's": strings.Fields(`provider model server apiToken agent outputStyle language timeFormat
		apiAddr dataDir sandboxImage natsUrl dbUrl autoMemoryDirectory
		providers.x.title providers.x.apiVersion providers.x.apiKey providers.x.authHeader providers.x.model providers.x.start
		remoteHosts.x.url remoteHosts.x.ssh remoteHosts.x.token remoteHosts.x.tokenEnv remoteHosts.x.caFile remoteHosts.x.defaultProjectDir
		remoteHosts.x.description remoteHosts.x.binary spellcheck.language spellcheck.color spinnerTipsOverride.tipsFile spinnerTipsOverride.label
		footerLinksRegexes.#.pattern footerLinksRegexes.#.url footerLinksRegexes.#.label claudeMd companyAnnouncements`),
	"a command": strings.Fields(`providers.x.apiKeyHelper budgetExceededCommand remoteHosts.x.tokenHelper statusLine.command fileSuggestion.command
		apiKeyHelper customHeadersHelper awsAuthRefresh awsCredentialExport gcpAuthRefresh`),
	"/mcp and onlybash mcp list say what is wrong with a server": strings.Fields(`mcpServers.x.type mcpServers.x.command mcpServers.x.url
		mcpServers.x.headersHelper mcpServers.x.cwd mcpServers.x.auth mcpServers.x.toolLoading mcpServers.x.oauth.ClientID mcpServers.x.oauth.AuthorizeURL
		mcpServers.x.oauth.TokenURL mcpServers.x.oauth.RegistrationURL mcpServers.x.oauth.authServerMetadataUrl mcpServers.x.oauth.callbackPort mcpServers.x.timeout`),
	"the zones that exist depend on the computer":           {"timeZone"},
	"below 0 the daemon never ends":                         {"daemonIdleMinutes"},
	"a negative number is none; it is about the look alone": strings.Fields("statusLine.padding statusLine.refreshInterval fileSuggestion.padding fileSuggestion.refreshInterval maxProseWidth"),
	"any one word can be a level of the provider's own; a slip and a sentence are named (TestCustomEffortInSettings)": {"effortLevel", "modelSettings.x.effortLevel"},
	"attribution holds texts": strings.Fields("attribution.commit attribution.pr attribution.sessionUrl attribution"),
}

// lenient are the keys whose wrong types stop nothing here, each with why.
var lenient = map[string]string{
	"sandbox.filesystem.ask.#": "a text is a path",
	"providers.x.apiKeyEnv":    "one text is a list of one", "mcpServers.x.oauth.Scopes": "one text is a list of one",
	"modelSettings.x.autoCompactWindow": "a number is right", "maxProseWidth": "documented: other values are ignored",
	"mcpServers.x.timeout": "/mcp says it", "enabledPlugins": "as in Claude Code, what is no switch is left out",
	"extraKnownMarketplaces": "as in Claude Code, what is no marketplace is left out", "attribution": "true and false are texts of the older form",
	// internal/hooks reads these, and what it cannot read counts as the restrictive value (TestLoadBroken there).
	"hooks": "internal/hooks", "disableAllHooks": "internal/hooks", "allowManagedHooksOnly": "internal/hooks", "enableHooks": "internal/hooks",
	"allowedHttpHookUrls": "internal/hooks", "httpHookAllowedEnvVars": "internal/hooks",
}

type settingLeaf struct {
	path string
	kind reflect.Kind
}

// settingLeavesOf lists the keys of the settings; x stands for a name of the
// person's and # for an entry of a list.
func settingLeavesOf(path string, t reflect.Type, depth int) (out []settingLeaf) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if depth > 5 {
		return nil
	}
	if t.Kind() == reflect.Struct && !reflect.PointerTo(t).Implements(unmarshaler) {
		k := keysOf(t)
		for _, name := range k.names {
			if name[0] != '$' {
				out = append(out, settingLeavesOf(strings.TrimPrefix(path+"."+name, "."), k.types[strings.ToLower(name)], depth+1)...)
			}
		}
		return out
	}
	if t.Kind() == reflect.Map || t.Kind() == reflect.Slice && t != reflect.TypeFor[json.RawMessage]() {
		e := t.Elem()
		for e.Kind() == reflect.Pointer {
			e = e.Elem()
		}
		if e.Kind() == reflect.Struct {
			below := ".x"
			if t.Kind() == reflect.Slice {
				below = ".#"
			}
			return settingLeavesOf(path+below, e, depth+1)
		}
	}
	return []settingLeaf{{path, t.Kind()}}
}

func settingAt(path, value string) string {
	parts := strings.Split(path, ".")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "#" {
			value = "[" + value + "]"
		} else {
			value = fmt.Sprintf("{%q:%s}", parts[i], value)
		}
		if i == 1 && parts[0] == "sandbox" { // without a mode it is Claude Code's, and off
			value = `{"mode":"workspace-write",` + value[1:]
		}
	}
	return value
}

// No value that does nothing goes unsaid (card #531): a wrong type stops the
// start, and a word or a number that nothing knows is named by onlybash config
// check, for each key of the settings. A new key that takes any text goes into
// anyValue with the reason.
func TestNoWrongValueGoesUnsaid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(t.TempDir())
	said := func(path, value string) string {
		if err := os.WriteFile(SettingsPath(), []byte(settingAt(path, value)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSettings(); err != nil {
			return "stops"
		}
		if _, problems := CheckFiles(); len(problems) > 0 {
			return "config check"
		}
		if len(Limits(true, nil)) > 0 {
			return "start"
		}
		return ""
	}
	free := map[string]bool{}
	for _, keys := range anyValue {
		for _, k := range keys {
			free[k] = true
		}
	}
	types := map[string][]reflect.Kind{
		`"nonsense"`: {reflect.String}, `-3`: {reflect.Int, reflect.Int64, reflect.Float64}, `true`: {reflect.Bool},
		`["nonsense"]`: {reflect.Slice}, `{"a":"b"}`: {reflect.Map, reflect.Struct},
	}
	leaves := settingLeavesOf("", reflect.TypeFor[Settings](), 0)
	if len(leaves) < 200 {
		t.Fatalf("only %d keys", len(leaves))
	}
	for _, l := range leaves {
		for value, kinds := range types {
			right := slices.Contains(kinds, l.kind)
			switch how := said(l.path, value); {
			case how != "" || lenient[l.path] != "":
			case !right:
				t.Errorf("%s: %s has the wrong type, and nothing is said", l.path, value)
			case (value == `"nonsense"` || value == `-3`) && !free[l.path]:
				t.Errorf("%s: %s is no value of it, and nothing is said", l.path, value)
			}
		}
	}
	have := map[string]bool{}
	for _, l := range leaves {
		have[l.path] = true
	}
	for k := range lenient {
		if !have[k] {
			t.Errorf("%s in lenient is no key any more", k)
		}
	}
}

// What restricts: a value that means nothing is said at the start, and does
// not take back what an earlier file says.
func TestWrongRestrictionsAreSaidAtTheStart(t *testing.T) {
	for _, c := range []struct{ settings, key string }{
		{`{"skillOverrides":{"review":"Off"}}`, "skillOverrides.review"},
		{`{"remoteHosts":{"h":{"url":"https://h.example","maxSessions":-1}}}`, "remoteHosts.h.maxSessions"},
	} {
		limitsHome(t, c.settings, "", "")
		if got := strings.Join(Limits(true, nil), "\n"); !strings.Contains(got, c.key+" in "+SettingsPath()+" has no effect") {
			t.Errorf("%s: %q", c.settings, got)
		}
	}
	dir := limitsHome(t, `{"skillOverrides":{"review":"off"}}`, `{"skillOverrides":{"review":"Off"}}`, "")
	trustFolder(t, dir)
	if got, err := SkillOverrides(dir); err != nil || got["review"] != "off" {
		t.Errorf("a wrong word in a later file turns the skill on: %q %v", got, err)
	}
	if st, err := LoadSettings(); err != nil || st.SkillOverrides["review"] != "off" {
		t.Errorf("a wrong word in a later file turns the skill on in the merged settings: %v", err)
	}
	// An empty value and null are no way to say "on" either.
	for _, v := range []string{`""`, `null`} {
		dir = limitsHome(t, `{"skillOverrides":{"review":"off"}}`, `{"skillOverrides":{"review":`+v+`}}`, "")
		trustFolder(t, dir)
		if got, err := SkillOverrides(dir); err != nil || got["review"] != "off" {
			t.Errorf("%s in a later file turns the skill on: %q %v", v, got, err)
		}
		if got := strings.Join(Limits(true, nil), "\n"); !strings.Contains(got, "skillOverrides.review in ") {
			t.Errorf("%s is not said: %q", v, got)
		}
	}
	// One entry of a Claude Code file that is no text leaves the others alone.
	dir = limitsHome(t, `{}`, "", "")
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"skillOverrides":{"deploy":true,"review":"off"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := SkillOverrides(dir); err != nil || got["review"] != "off" {
		t.Errorf("a wrong entry beside it turns the skill on: %q %v", got, err)
	}
	dir = limitsHome(t, `{"maxEffortLevel":"low"}`, `{"maxEffortLevel":"lowest"}`, `{"maxEffortLevel":"none"}`)
	if got := EffortCap(dir, nil)("m"); got != "low" {
		t.Errorf("a wrong word in a later file lifts maxEffortLevel to %q", got)
	}
	limitsHome(t, `{"skillOverrides":{"review":"on","deploy":"off"}}`, "", "")
	if got := Limits(true, nil); len(got) > 0 {
		t.Errorf("%q", got)
	}
}
