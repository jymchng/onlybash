//go:build e2e && linux

package e2e

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// opened are the starts in a terminal. steps types what makes the settings
// show, and calls look at each screen that counts, or glance where the screen
// does not come to rest.
var opened = []struct {
	start
	steps func(p *terminal, glance, look func())
}{
	{
		start: start{
			name:  "screen settings",
			files: map[string]string{"garden/fern.txt": "x", "~/names.sh": "#!/bin/sh\necho named-by-a-program.txt\n", "~/editor.sh": "#!/bin/sh\ncat \"$1\" > \"$HOME/edited.txt\"\n"},
			env:   []string{"EDITOR={home}/editor.sh", "ONLYBASH_DISABLE_CRON=1"},
			settings: `{"companyAnnouncements":["Water the ferns first"],"statusLine":{"type":"command","command":"echo status-of-the-walk"},"theme":"light",
				"showTurnDuration":false,"spinnerVerbs":{"mode":"replace","verbs":["Composting"]},"spinnerTipsOverride":{"label":"Garden tip","tips":["Prune in March"],"excludeDefault":true},
				"footerLinksRegexes":[{"type":"regex","pattern":"(?<key>FERN-\\d+)","url":"https://garden.example.com/{key}","label":"leaf {key}"}],
				"emojiCompletionEnabled":false,"respondToBashCommands":false,"maxProseWidth":44,"externalEditorContext":true,"fileSuggestion":{"type":"command","command":"{home}/names.sh"},
				"terminalTitleFromRename":false}`,
			probes: []probe{
				shows("setting companyAnnouncements", "Water the ferns first"),
				shows("setting statusLine.command", "status-of-the-walk"),
				{"setting theme", func(s *seen) bool { return strings.Contains(s.colours, lightAccent) }},
				showsNot("setting showTurnDuration", "120 tokens"),
				shows("setting spinnerVerbs.verbs", "Composting"),
				shows("setting spinnerTipsOverride.label", "Garden tip"),
				shows("setting spinnerTipsOverride.tips", "Prune in March"),
				shows("setting footerLinksRegexes.*.pattern", "leaf FERN-12"),
				shows("setting footerLinksRegexes.*.url", "garden.example.com/FERN-12"),
				shows("setting emojiCompletionEnabled", "❯ :fern: :heart:"),
				{"setting respondToBashCommands", func(s *seen) bool { return strings.Count(s.headers, "POST ") == 3 }},
				{"setting maxProseWidth", func(s *seen) bool { return strings.Contains(s.screen, "breakfast, although\n") }},
				{"setting externalEditorContext", func(s *seen) bool { return strings.Contains(s.read("~/edited.txt"), "lighthouse") }},
				shows("setting fileSuggestion.command", "named-by-a-program.txt"),
				asksNot("variable ONLYBASH_DISABLE_CRON", `"name":"reminder"`),
				{"setting terminalTitleFromRename", func(s *seen) bool { return !strings.Contains(s.screen, "title: ✓ greenhouse") }},
			},
		},
		steps: func(p *terminal, glance, look func()) {
			look()
			p.say("slow 25 FERN-12")
			p.wait("word3")
			for i := 0; i < 100 && !strings.Contains(p.screen(), "word25"); i++ { // what is there only while the turn runs
				glance()
				time.Sleep(200 * time.Millisecond)
			}
			p.waitStill()
			look()
			p.say("say FERN-12")
			p.wait("You said: say FERN-12")
			p.settled()
			look()
			p.keys("!", "echo", "Space", "leaf", "Enter")
			p.waitStill()
			look()
			p.say("tell a story")
			p.wait("celebration.")
			p.settled()
			look()
			p.keys("C-g")
			time.Sleep(time.Second)
			p.say("/rename greenhouse")
			p.settled()
			look()
			p.keys(":fern: :heart:")
			p.settled()
			look()
			p.keys("C-u")
			p.typed("@")
			p.settled()
			look()
		},
	},
	{
		start: start{
			name:  "more screen settings",
			files: map[string]string{".gitignore": "secret-shed.txt\n", "secret-shed.txt": "x"},
			settings: `{"interfaceLanguage":"de","permissions":{"defaultMode":"acceptEdits","allow":["Bash(seq *)"]},"editorMode":"vim","vimInsertModeRemaps":{"jj":"<Esc>"},"viewMode":"verbose","timeFormat":"%Y-in-the-garden","respectGitignore":false,
				"promptSuggestionEnabled":true,"spinnerTipsEnabled":false}`,
			env:  []string{"ONLYBASH_DISABLE_MOUSE=1"},
			args: []string{"--name", "harvest"},
			probes: []probe{
				shows("setting interfaceLanguage", "Tastenkürzel"),
				shows("setting permissions.defaultMode", "Änderungen"),
				shows("flag chat --name", "harvest"),
				shows("setting editorMode", "INSERT"),
				shows("setting vimInsertModeRemaps", "❯ fer ─"),
				shows("setting timeFormat", "-in-the-garden"),
				shows("setting respectGitignore", "secret-shed.txt"),
				{"variable ONLYBASH_DISABLE_MOUSE", func(s *seen) bool { return strings.Contains(s.screen, "mouse: 0") }},
			},
		},
		steps: func(p *terminal, _, look func()) {
			look()
			p.say("run: seq 100 110")
			p.waitStill()
			look()
			p.keys("?")
			p.settled()
			look()
			p.keys("?")
			p.typed("@secret")
			p.settled()
			look()
			p.keys("C-u")
			p.keys("fernjj")
			p.settled()
			p.keys("x") // in normal mode it takes the last letter away
			p.settled()
			look()
		},
	},
}

// lightAccent is a colour that only the light theme has.
const lightAccent = "38;5;126m"

func TestEverySettingShows(t *testing.T) {
	t.Parallel()
	for i := range opened {
		g := &opened[i]
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			begun := time.Now()
			see := func(on bool) *seen {
				w, r := g.prepare(t, on)
				s := &seen{walk: w}
				args := g.args
				if !on {
					args = nil
				}
				p := w.open(100, args...)
				p.until("it does not open", func(screen string) bool { return regexp.MustCompile(`(?m)^❯ `).MatchString(screen) })
				glance := func() { s.screen += p.screen() + "\n" }
				g.steps(p, glance, func() {
					s.screen += p.settled() + "\n" + p.mustTmux("display-message", "-p", "-t", p.name, "title: #{pane_title}\nmouse: #{mouse_any_flag}\n")
					s.colours += p.mustTmux("capture-pane", "-pe", "-t", p.name)
				})
				r.Lock()
				defer r.Unlock()
				s.asked, s.headers = r.asked.String(), r.headers.String()
				return s
			}
			both(t, g.name, g.probes, see)
			t.Logf("%d of them: %v", len(g.probes), time.Since(begun).Round(time.Millisecond))
		})
	}
}
