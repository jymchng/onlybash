//go:build e2e && linux

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Settings, flags and environment variables are given to the built program, and
// what they do is seen from outside: in what the model is sent, in the output,
// on the screen, in the files (card #531). Each is looked for in a start with
// it and in a start without: a probe that finds it in both proves nothing, and
// one that finds it in neither says that the program ignores it.

// seen is what a start left to look at.
type seen struct {
	*walk
	asked   string // the bodies of all requests to the model, their strings unquoted
	headers string
	out     string // stdout and stderr of the commands
	screen  string
	colours string // the screen with its escape sequences
}

type probe struct {
	what string // as in cmd/onlybash/testdata/what-counts.txt
	seen func(*seen) bool
}

// start is one way to start the program, with many things set at once.
type start struct {
	name     string
	settings string            // of the user's file, beside the provider
	always   string            // the same, but there in both starts
	local    string            // of the project's settings.local.json
	files    map[string]string // ~/ is the home folder; they are there in both starts
	env      []string
	args     []string   // before those of each command
	run      [][]string // the commands
	probes   []probe
}

func asks(what, text string) probe {
	return probe{what, func(s *seen) bool { return strings.Contains(s.asked, text) }}
}

func asksNot(what, text string) probe {
	return probe{what, func(s *seen) bool { return !strings.Contains(s.asked, text) }}
}

func sends(what, header string) probe {
	return probe{what, func(s *seen) bool { return strings.Contains(s.headers, header) }}
}

func says(what, text string) probe {
	return probe{what, func(s *seen) bool { return strings.Contains(s.out, text) }}
}

func saysNot(what, text string) probe {
	return probe{what, func(s *seen) bool { return !strings.Contains(s.out, text) }}
}

func shows(what, text string) probe {
	return probe{what, func(s *seen) bool { return strings.Contains(oneLine(s.screen), text) }}
}

func showsNot(what, text string) probe {
	return probe{what, func(s *seen) bool { return !strings.Contains(oneLine(s.screen), text) }}
}

// leaves looks for a file; a * in the path is any name.
func leaves(what, path string) probe {
	return probe{what, func(s *seen) bool { return len(s.find(path)) > 0 }}
}

func leavesNot(what, path string) probe {
	return probe{what, func(s *seen) bool { return len(s.find(path)) == 0 }}
}

func (w *walk) at(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(w.dir, "home", rest)
	}
	return filepath.Join(w.project, path)
}

func (w *walk) find(path string) []string {
	found, _ := filepath.Glob(w.at(path))
	return found
}

func (w *walk) read(path string) string {
	data, _ := os.ReadFile(w.at(path))
	return string(data)
}

// recorder is the stand-in model, with a memory for what it was sent.
type recorder struct {
	sync.Mutex
	asked, headers strings.Builder
}

func (r *recorder) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(body))
	r.Lock()
	r.asked.WriteString(unquoted(body) + "\n")
	fmt.Fprintf(&r.headers, "%s %s\n", req.Method, req.URL.Path)
	_ = req.Header.Write(&r.headers)
	r.Unlock()
	standIn(rw, req)
}

// unquoted is JSON with the line ends and quotes of its strings as they are
// meant, also of JSON in JSON.
func unquoted(body []byte) string {
	return strings.NewReplacer(`\\n`, "\n", `\n`, "\n", `\\\"`, `"`, `\"`, `"`, `\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(body))
}

// prepare makes a home for a start, with what is set or without.
func (g *start) prepare(t *testing.T, on bool) (*walk, *recorder) {
	w := newWalk(t)
	w.closedOff()
	r := &recorder{}
	model := httptest.NewServer(r)
	t.Cleanup(model.Close)
	settings := map[string]any{}
	if err := json.Unmarshal([]byte(`{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","model":"standin-1","baseUrl":"`+model.URL+`/v1"}}}`), &settings); err != nil {
		t.Fatal(err)
	}
	for text, there := range map[string]bool{g.always: true, g.settings: on} {
		if text == "" || !there {
			continue
		}
		var more map[string]any
		if err := json.Unmarshal([]byte(w.here(strings.ReplaceAll(text, "{model}", model.URL))), &more); err != nil {
			t.Fatalf("%s: %v", g.name, err)
		}
		join(settings, more)
	}
	data, _ := json.Marshal(settings)
	w.write(w.at("~/.onlybash/settings.json"), string(data))
	if on && g.local != "" {
		w.write(w.at(".onlybash/settings.local.json"), g.local)
	}
	for path, text := range g.files {
		w.write(w.at(path), w.here(text))
		if strings.HasPrefix(text, "#!") {
			if err := os.Chmod(w.at(path), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	if on {
		for _, v := range g.env {
			w.env = append(w.env, w.here(v))
		}
	}
	return w, r
}

// here puts the walk's folders into a text.
func (w *walk) here(text string) string {
	return strings.NewReplacer("{home}", filepath.Join(w.dir, "home"), "{project}", w.project, "{dir}", w.dir).Replace(text)
}

func join(to, from map[string]any) {
	for k, v := range from {
		below, ok := v.(map[string]any)
		if into, both := to[k].(map[string]any); ok && both {
			join(into, below)
		} else {
			to[k] = v
		}
	}
}

func (g *start) begin(t *testing.T, on bool) *seen {
	w, r := g.prepare(t, on)
	s := &seen{walk: w}
	for _, args := range g.run {
		var line []string
		if on && (args[0] == "-p" || len(g.run) == 1) {
			line = append(line, g.args...)
		}
		for i := range line {
			line[i] = w.here(line[i])
		}
		out, _ := w.started("", append(line, args...)...)
		s.out += out
	}
	r.Lock()
	defer r.Unlock()
	s.asked, s.headers = r.asked.String(), r.headers.String()
	return s
}

// both starts the program with what is set and without, at the same time, and
// compares.
func both(t *testing.T, name string, probes []probe, begin func(on bool) *seen) {
	t.Helper()
	var with, without *seen
	var wait sync.WaitGroup
	wait.Go(func() { with = begin(true) })
	wait.Go(func() { without = begin(false) })
	wait.Wait()
	if with != nil && without != nil { // else it has failed already
		compare(t, name, probes, with, without)
	}
}

// compare looks for each probe in both.
func compare(t *testing.T, name string, probes []probe, with, without *seen) {
	t.Helper()
	missing, idle := false, false
	for _, p := range probes {
		switch on, off := p.seen(with), p.seen(without); {
		case !on:
			missing = true
			t.Errorf("%s: %s is ignored", name, p.what)
		case off:
			t.Errorf("%s: %s: the same is seen without it, so this proves nothing", name, p.what)
			idle = true
		}
	}
	if missing {
		t.Logf("%s\n──── output ────\n%s\n──── screen ────\n%s\n──── requests ────\n%s\n%s", name, with.out, with.screen, with.headers, with.asked)
	}
	if idle {
		t.Logf("%s, with nothing set\n──── output ────\n%s\n──── screen ────\n%s\n──── requests ────\n%s", name, without.out, without.screen, without.headers)
	}
}

func TestEverySettingCounts(t *testing.T) {
	t.Parallel()
	for i := range printed {
		g := &printed[i]
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			begun := time.Now()
			both(t, g.name, g.probes, func(on bool) *seen { return g.begin(t, on) })
			t.Logf("%d of them: %v", len(g.probes), time.Since(begun).Round(time.Millisecond))
		})
	}
}

// The table that says which test sees what names this one for the probes here.
func TestTheTableNamesTheseProbes(t *testing.T) {
	const counts, shows = "TestEverySettingCounts", "TestEverySettingShows"
	here := map[string]string{}
	note := func(test string, probes []probe) {
		for _, p := range probes {
			if here[p.what] != "" {
				t.Errorf("%s is probed twice", p.what)
			}
			here[p.what] = test
		}
	}
	for _, g := range printed {
		note(counts, g.probes)
	}
	for _, g := range opened {
		note(shows, g.probes)
	}
	t.Logf("%d settings, flags and variables", len(here))
	data, err := os.ReadFile("../../cmd/onlybash/testdata/what-counts.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)^(.*) \| yes \| (`+counts+`|`+shows+`)$`).FindAllStringSubmatch(string(data), -1) {
		if here[m[1]] != m[2] {
			t.Errorf("%s: what-counts.txt says that %s probes it", m[1], m[2])
		}
		delete(here, m[1])
	}
	for _, what := range slices.Sorted(maps.Keys(here)) {
		t.Errorf("%s | yes | %s: this line is missing in what-counts.txt", what, here[what])
	}
}
