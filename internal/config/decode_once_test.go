package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const someSettings = `{"provider":"p","model":"m","odd":1,"voice":true,
"env":{"A":"1"},"allowedModels":["a","b"],"availableModels":["a"],
"providers":{"p":{"api":"openai","baseUrl":"http://127.0.0.1:1/v1","headers":{"X":"y"},"reasoning":{"efforts":["low"],"off":{"a":{"b":[1]}}}}},
"permissions":{"allow":["Bash(ls:*)"],"deny":["Read(x)"]},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]},
"sandbox":{"mode":"workspace-write"}}`

// Whoever reads the settings gets them as if they had just been decoded, also
// after others have changed theirs.
func TestDecodeKnownIsYourOwn(t *testing.T) {
	var want, first Settings
	if err := decodeAnew([]byte(someSettings), &want); err != nil {
		t.Fatal(err)
	}
	if err := decodeKnown([]byte(someSettings), &first); err != nil {
		t.Fatal(err)
	}
	var again Settings
	if err := decodeKnown([]byte(someSettings), &again); err != nil || !reflect.DeepEqual(want, again) {
		t.Fatalf("%v\n%+v\n%+v", err, again, want)
	}
	if n := spoil(reflect.ValueOf(&first).Elem()); n < 10 {
		t.Fatalf("the test changed only %d values", n)
	}
	first.unknown[0].path = "changed"
	var last Settings
	if err := decodeKnown([]byte(someSettings), &last); err != nil || !reflect.DeepEqual(want, last) {
		t.Errorf("one reader's change reaches the next: %v\n%+v\n%+v", err, last, want)
	}
}

// spoil changes, in place, everything that v points to.
func spoil(v reflect.Value) (n int) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() {
				n += spoil(v.Field(i))
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			n += spoil(v.Elem())
		}
	case reflect.Interface:
		if !v.IsNil() && (v.Elem().Kind() == reflect.Map || v.Elem().Kind() == reflect.Slice) {
			n += spoil(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			n += spoil(v.Index(i))
		}
		for i := range v.Len() {
			v.Index(i).SetZero()
			n++
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(v.MapIndex(k))
			spoil(e)
			v.SetMapIndex(k, reflect.Value{})
			n++
		}
	default:
		if v.CanSet() {
			v.SetZero()
			n++
		}
	}
	return n
}

// cloneInto cannot copy what an unexported field points to.
func TestSettingsHideNothing(t *testing.T) {
	// decodeKnown copies the first two. A decoded file has no efforts, no envFrom, no repairs,
	// no tips of a project and no Dropped yet: they come when files are merged.
	// Nobody changes the error of a rule.
	known := map[string]bool{"Settings.unknown": true, "Settings.limits": true, "Settings.repairs": true, "Settings.efforts": true,
		"Settings.envFrom": true, "Settings.SpinnerTipsOverride.project": true,
		"Settings.Dropped.unknown": true, "Settings.AllowedMcpServers.bad": true}
	seen := map[reflect.Type]bool{}
	var walk func(typ reflect.Type, path string)
	walk = func(typ reflect.Type, path string) {
		if seen[typ] {
			return
		}
		seen[typ] = true
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			walk(typ.Elem(), path)
		case reflect.Struct:
			for i := range typ.NumField() {
				f := typ.Field(i)
				if !f.IsExported() && !sharesNothing(f.Type) && !known[path+"."+f.Name] {
					t.Errorf("%s.%s: decodeKnown has to copy it itself", path, f.Name)
				}
				if f.IsExported() {
					walk(f.Type, path+"."+f.Name)
				}
			}
		}
	}
	walk(reflect.TypeFor[Settings](), "Settings")
}

// A changed file counts at the next look, and only so many are remembered.
func TestDecodedFilesFollowTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for i := range 3 * maxDecoded {
		if err := os.WriteFile(path, fmt.Appendf(nil, `{"model":"m%04d"}`, i), 0o600); err != nil {
			t.Fatal(err)
		}
		if s, err := readKnown(path); err != nil || s.Model != fmt.Sprintf("m%04d", i) {
			t.Fatalf("%d: %+v %v", i, s, err)
		}
	}
	decoded.RLock()
	n := len(decoded.files)
	decoded.RUnlock()
	if n > maxDecoded {
		t.Errorf("%d contents remembered", n)
	}
	for range 2 { // what is wrong is said each time
		var s Settings
		if err := decodeKnown([]byte(`{"model":7}`), &s); err == nil {
			t.Error("no error")
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 100 {
				var s Settings
				if err := decodeKnown(fmt.Appendf(nil, `{"model":"m","env":{"A":"%d"}}`, i%40), &s); err != nil {
					t.Error(err)
				}
				s.Env["A"] = "x"
			}
		})
	}
	wg.Wait()
}

// A turn asks for the settings many times: reading files that have not changed
// must not take them apart again.
func TestLoadSettingsAgainIsCheap(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	if err := os.WriteFile(SettingsPath(), []byte(someSettingsKnown), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() {
		if _, err := LoadSettings(); err != nil {
			t.Fatal(err)
		}
	}
	load()
	n := testing.AllocsPerRun(20, load)
	// What it costs otherwise, on this system: how often opening and looking
	// for files allocates differs.
	i := 0
	anew := testing.AllocsPerRun(20, func() {
		i++
		changed := strings.Replace(someSettingsKnown, `"A":"1"`, fmt.Sprintf(`"A":"%d again"`, i), 1)
		if err := os.WriteFile(SettingsPath(), []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
		load()
	})
	t.Logf("%.0f allocations, %.0f when the file has changed", n, anew)
	if anew-n < 50 { // about 100, of which writing the file is 5
		t.Errorf("LoadSettings allocates %.0f times, and %.0f times when the file has changed: it was taken apart again", n, anew)
	}
}

const someSettingsKnown = `{"provider":"p","model":"m","env":{"A":"1"},
"providers":{"p":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","model":"m"}},
"permissions":{"allow":["Bash(ls:*)"],"deny":["Read(x)"]}}`

func BenchmarkLoadSettings(b *testing.B) {
	b.Setenv("ONLYBASH_HOME", b.TempDir())
	b.Chdir(b.TempDir())
	if err := os.WriteFile(SettingsPath(), []byte(someSettingsKnown), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := LoadSettings(); err != nil {
			b.Fatal(err)
		}
	}
}
