package main

// CLI inventory (PRD-036): the command surface, provider catalogue, settings
// keys and usage text, pinned as a golden file. Run with -update after an
// intentional change, and explain the diff in the PRD that caused it.

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

var updateInventory = flag.Bool("update", false, "rewrite inventory golden files")

func TestCLIInventory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	var lines []string
	lines = append(lines, "commands:")
	var cmds []string
	for name := range subcommands {
		cmds = append(cmds, name)
	}
	sort.Strings(cmds)
	for _, c := range cmds {
		lines = append(lines, "  "+c)
	}

	lines = append(lines, "providers:")
	providers := cfg.ProviderNames()
	sort.Strings(providers)
	for _, p := range providers {
		lines = append(lines, "  "+p)
	}

	lines = append(lines, "settings:")
	var keys []string
	settingsKeys(reflect.TypeOf(config.Settings{}), "", &keys)
	seen := map[string]bool{}
	var unique []string
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			unique = append(unique, k)
		}
	}
	sort.Strings(unique)
	for _, k := range unique {
		lines = append(lines, "  "+k)
	}

	lines = append(lines, "usage:")
	for _, l := range strings.Split(strings.TrimRight(usage(), "\n"), "\n") {
		lines = append(lines, "  "+l)
	}

	path := filepath.Join("testdata", "inventory.golden")
	data := []byte(strings.Join(lines, "\n") + "\n")
	if *updateInventory {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run go test ./cmd/onlybash -run TestCLIInventory -update)", path, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("CLI inventory changed; run -update and explain the diff in the PRD that changed it:\n--- got\n%s\n--- want\n%s", data, want)
	}
}

// settingsKeys walks a settings type and records every JSON key path.
func settingsKeys(t reflect.Type, prefix string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[json.RawMessage]() { // any JSON, checked elsewhere
		*out = append(*out, prefix)
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")[0]
			if tag == "-" {
				continue
			}
			name := f.Name
			if tag != "" {
				name = tag
			}
			key := name
			if prefix != "" {
				key = prefix + "." + name
			}
			settingsKeys(f.Type, key, out)
		}
	case reflect.Map:
		*out = append(*out, prefix+"{}")
		settingsKeys(t.Elem(), prefix+"{}.", out)
	case reflect.Slice, reflect.Array:
		*out = append(*out, prefix+"[]")
		settingsKeys(t.Elem(), prefix+"[].", out)
	default:
		*out = append(*out, prefix)
	}
}
