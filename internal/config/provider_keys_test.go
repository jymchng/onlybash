package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Every key of a provider in the user's file reaches the merged settings.
// promptCache did not: it was documented and checked, and nothing read it
// (card #531).
func TestEveryProviderKeyIsMerged(t *testing.T) {
	samples := map[string]string{
		"title": `"T"`, "api": `"responses"`, "baseUrl": `"https://x.example"`, "apiVersion": `"2024"`, "auth": `"none"`, "apiKey": `"k"`,
		"apiKeyEnv": `["K"]`, "apiKeyHelper": `"echo k"`, "authHeader": `"X-K"`, "headers": `{"X-A":"b"}`, "promptCache": `"key"`,
		"reasoning": `{"replay":"never"}`, "model": `"m"`, "models": `["m"]`, "discoverModels": `true`, "modelPricing": `{"m":{"input":1}}`,
		"aliases": `["a"]`, "local": `true`, "start": `"serve"`, "hidden": `true`, "disabled": `true`,
	}
	typ := reflect.TypeFor[ProviderSettings]()
	for i := range typ.NumField() {
		key, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if key == "$comment" || key == "-" {
			continue
		}
		if samples[key] == "" {
			t.Errorf("providers.*.%s is new: give it a sample here", key)
			continue
		}
		text := `{"providers":{"walk":{"` + key + `":` + samples[key] + `}}}`
		limitsHome(t, text, "", "")
		st, err := LoadSettings()
		if err != nil {
			t.Fatal(err)
		}
		var file Settings
		if err := json.Unmarshal([]byte(text), &file); err != nil {
			t.Fatal(err)
		}
		if key == "disabled" { // it takes the provider away
			if _, there := st.Providers["walk"]; there {
				t.Error("providers.*.disabled is ignored")
			}
			continue
		}
		got, want := reflect.ValueOf(st.Providers["walk"]).Field(i), reflect.ValueOf(file.Providers["walk"]).Field(i)
		if !reflect.DeepEqual(got.Interface(), want.Interface()) {
			t.Errorf("providers.*.%s is ignored: %v, not %v", key, got, want)
		}
	}
}
