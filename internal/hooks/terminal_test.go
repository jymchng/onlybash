package hooks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Card #436: only the documented sequences pass, and nothing hides in one.
func TestTerminalSequence(t *testing.T) {
	for _, s := range []string{
		"\a", "\a\a", "\x1b]0;title\a", "\x1b]1;icon\x1b\\", "\x1b]2;Grüße 👩‍💻\a", "\x1b]0;\a",
		"\x1b]9;Build done\a", "\x1b]9;3 tests failed; see a.go\x1b\\", "\x1b]9;4;1;50\a", "\x1b]9;4;0\a", "\x1b]9;4\a",
		"\x1b]99;;Hello\x1b\\", "\x1b]99;i=1:d=0:p=title;Hello\x1b\\\x1b]99;i=1:p=body;World\x1b\\",
		"\x1b]777;notify;Claude Code;Needs your attention\a", "\x1b]777;notify;t;b\a\a\x1b]2;x\a",
	} {
		if got := TerminalSequence(s); strings.Join(got, "") != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	clip := "\x1b]52;c;ZXZpbA==\a"
	for _, s := range []string{
		"", "text", "\x1b", "\x1b]", "\x1b]0", "\x1b]0;open", "\x1b]0;x\x1b", "\x1b]0\a", "\n",
		// Other kinds, alone and beside an allowed one.
		"\x1b[2J", "\x1b[31mred\x1b[0m", clip, "\x1b]4;1;red\a", "\x1b]8;;https://x.example\a", "\x1b]1337;File=:AA\a", "\x1b]10;?\a", "\x1b]133;A\a",
		"\x1bc", "\x1bPq\x1b\\", "\x1b_G\x1b\\", "\a" + clip, "\x1b]0;x\a" + clip, clip + "\x1b]0;x\a", "\x1b]0;x\a\x1b[2J", "\x1b]0;x\atext",
		// Hidden in the text of an allowed one.
		"\x1b]0;" + clip, "\x1b]0;a\x1b]52;c;ZXZpbA==\a", "\x1b]9;a\x1b[2J\a", "\x1b]0;a\x1b\x1b\\\a", "\x1b]777;notify;a\x1b\\" + clip, "\x1bPtmux;\x1b\x1b]0;x\a\x1b\\",
		"\x1b]0;a\u009d52;c;ZXZpbA==\a", "\x1b]0;a\u009c\u009b2J\a", "\x1b]0;a\x9b2J\a", "\x1b]0;a\x9c\x9d52;c;AA\a", "\x1b]0;a\x18\x1b[2J\a", "\x1b]0;a\x1a\a",
		"\x1b]0;a\nb\a", "\x1b]0;a\rb\a", "\x1b]0;a\x00\a", "\x1b]0;a\x7f\a", "\x1b]0;a\u202eb\a", "\u009d0;x\a",
		// Another spelling of the number, or a command of the same number.
		"\x1b]00;x\a", "\x1b]52;0;x\a", "\x1b] 0;x\a", "\x1b]0 ;x\a", "\x1b]l;x\a", "\x1b]9\a", "\x1b]9;\a", "\x1b]9;7;calc\a", "\x1b]9;6;Close\a", "\x1b]9;9;/tmp\a",
		"\x1b]9;1;9999\a", "\x1b]9;5\a", "\x1b]9;12\a", "\x1b]9;4;1;x\a", "\x1b]777;x\a", "\x1b]777;precmd;x\a", "\x1b]777;notify\a",
		"\x1b]99;x\a", "\x1b]99;i=1:p=?;\a", "\x1b]99;i=x:a=report;hi\a", "\x1b]99;c=1;hi\a", "\x1b]99;p=alive;\a",
		"\x1b]0;" + strings.Repeat("x", maxSequence) + "\a",
	} {
		if got := TerminalSequence(s); got != nil {
			t.Errorf("%q passed as %q", s, got)
		}
	}
}

// It comes with hook.finished, whatever else the event does with the output.
func TestTerminalSequenceOfAHook(t *testing.T) {
	const good, bad = "\x1b]9;done\a", "\x1b]9;done\a\x1b]52;c;AA\a"
	for name, c := range map[string]struct{ event, seq, exit, want string }{
		"stop":            {Stop, good, "0", good},
		"silent":          {StopFailure, good, "0", good},
		"silent, exit 2":  {Interrupt, good, "2", good},
		"dropped":         {Stop, bad, "0", ""},
		"dropped, silent": {Notification, bad, "0", ""},
		"of a worktree":   {WorktreeCreate, good, "0", ""},
	} {
		out, _ := json.Marshal(map[string]string{"terminalSequence": c.seq})
		w := newWorld(t)
		w.write("out.json", string(out))
		var l log
		w.ready(hook(c.event, "", command("cat out.json; exit "+c.exit))).Run(context.Background(), Request{Event: c.event}, l.emit)
		last := l.events[len(l.events)-1]
		if got, _ := last["terminal_sequence"].(string); got != c.want {
			t.Errorf("%s: %q in %v", name, got, last)
		}
		if ignored, _ := last["ignored_fields"].([]string); c.event == Stop && (len(ignored) > 0) != (c.want == "") {
			t.Errorf("%s: ignored %v", name, ignored)
		}
	}
}

func TestAsyncSaid(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "plain text": "", "7": "", "null": "", `{"level":"info"}`: "",
		`{"systemMessage":"m"}`: "m",
		"{\n \"hookSpecificOutput\": {\n  \"additionalContext\": \"c\"\n }\n}":                                                                       "c",
		"working\n{\"level\":\"info\"}\n" + `{"systemMessage":"m","hookSpecificOutput":{"hookEventName":"Stop","additionalContext":"c"}}` + "\ndone": "c\nm",
		`{"systemMessage":["m"],"hookSpecificOutput":{"additionalContext":"c"}}`:                                                                     "c",
		`{"systemMessage":"m","hookSpecificOutput":{"additionalContext":7}}`:                                                                         "m",
		`{"systemMessage":"m","hookSpecificOutput":"x"}`:                                                                                             "m",
		`{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"c"}}`:                                                            "",
	} {
		if got := asyncSaid(Stop, in); got != want {
			t.Errorf("%q says %q, want %q", in, got, want)
		}
	}
}
