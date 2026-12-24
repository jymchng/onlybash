package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func commandsOf(t *testing.T, body, args string, vars ...string) (cmds []Part, text string) {
	t.Helper()
	parts, err := Skill{source: pluginSource{inline: &body, vars: vars}}.Parts(args)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts {
		if p.Command != "" {
			cmds = append(cmds, p)
			text += "<>"
		} else {
			text += p.Text
		}
	}
	return cmds, text
}

func TestCommandsInADocument(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body, args, text string
		cmds             []string
	}{
		"start of a line and after a blank": {"!`a b`\nBranch: !`git branch` !`x`.", "", "<>\nBranch: <> <>.", []string{"a b", "git branch", "x"}},
		"after another character":           {"KEY=!`cmd` and (!`cmd`)", "", "KEY=!`cmd` and (!`cmd`)", nil},
		"not closed on its line":            {"!`cmd\nmore`", "", "!`cmd\nmore`", nil},
		"empty":                             {"a !` ` b", "", "a !` ` b", nil},
		"a block":                           {"## Env\n```!\nnode -v\ngit status\n```\nend", "", "## Env\n<>\nend", []string{"node -v\ngit status"}},
		"a block with CRLF":                 {"x\r\n```!\r\nnode -v\r\n```\r\ny", "", "x\n<>\ny", []string{"node -v"}},
		"a block that does not end":         {"```!\nrm x", "", "```!\nrm x", nil},
		"an ordinary block":                 {"```sh\nls\n```", "", "```sh\nls\n```", nil},
		"an argument is not a command":      {"Do $ARGUMENTS", "!`touch x`", "Do !`touch x`", nil},
		"nor a block":                       {"$ARGUMENTS", "```!\ntouch x\n```", "```!\ntouch x\n```", nil},
		"nor one put behind the text":       {"Do", "!`touch x`", "Do\n\nARGUMENTS: !`touch x`", nil},
		"plain words":                       {"!`gh pr view $0 --repo $1`", "42 a/b", "<>", []string{"gh pr view 42 --repo a/b"}},
		"no such argument, and an escape":   {"!`awk '{print $1, \\$0}' f`", "", "<>", []string{"awk '{print $1, $0}' f"}},
		"no arguments":                      {"!`git log $ARGUMENTS`", "", "<>", []string{"git log"}},
	} {
		cmds, text := commandsOf(t, c.body, c.args)
		var got []string
		for _, p := range cmds {
			if p.Err != nil {
				t.Errorf("%s: %v", name, p.Err)
			}
			got = append(got, strings.TrimSpace(p.Command))
		}
		if text != c.text || !reflect.DeepEqual(got, c.cmds) {
			t.Errorf("%s:\n%q %q\nwant\n%q %q", name, text, got, c.text, c.cmds)
		}
	}
}

// Whatever a person or the model gives as arguments stays one word of data
// for a real shell, or the command is not used.
func TestArgumentsAreNotCommands(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "INJECTED")
	hostile := []string{
		"; touch " + bad, "$(touch " + bad + ")", "`touch " + bad + "`", "x\ntouch " + bad, "' ; touch " + bad + " ; '",
		`" ; touch ` + bad + ` ; "`, "& touch " + bad, "| touch " + bad, `\' ; touch ` + bad + ` #`, "> " + bad, ") ; touch " + bad + " ; (",
		"EOF\ntouch " + bad + "\nEOF", "a[$(touch " + bad + ")]", "}; touch " + bad + "; {", `$'\' ; touch ` + bad, "it's", "a  b", "~", "*", "A=b",
	}
	used := []string{ // the argument reaches the program as it is
		"printf %s $ARGUMENTS", `printf %s "$ARGUMENTS"`, "printf %s '$ARGUMENTS'", `printf "%s" "$ARGUMENTS" # it's`, "# it's\nprintf %s $ARGUMENTS",
		`printf %s $(printf x >/dev/null)$ARGUMENTS`, `V="$ARGUMENTS"; printf %s "$V"`, "printf %s \\\n$ARGUMENTS", `printf %s\\n $ARGUMENTS >/dev/null; printf %s $ARGUMENTS`,
	}
	refused := []string{
		`printf %s "$(printf x)" $ARGUMENTS`, // could be read, but quotes in quotes are where a mistake would hide
		"cat <<EOF\n$ARGUMENTS\nEOF", "eval printf %s $ARGUMENTS", `sh -c "printf %s $ARGUMENTS"`, `/bin/bash -o pipefail -c "printf $ARGUMENTS"`, `printf %s "$(printf %s "$ARGUMENTS")"`,
		"echo `printf %s $ARGUMENTS`", "# $ARGUMENTS\ntrue", "echo $(( $ARGUMENTS ))", "[[ $ARGUMENTS -eq 1 ]]", `echo "$ARGUMENTS" | sh`, "echo $ARGUMENTS | sudo bash -s",
		"awk \"BEGIN { $ARGUMENTS }\"", "sed -n 's/x/$ARGUMENTS/' f", "a[$ARGUMENTS]=1", "echo $$$ARGUMENTS", "echo ${x:-$ARGUMENTS}", `python3 -c "print('$ARGUMENTS')"`, "ssh host ls $ARGUMENTS", "let $ARGUMENTS",
	}
	for _, arg := range hostile {
		for _, body := range used {
			cmds, _ := commandsOf(t, "```!\n"+body+"\n```", arg)
			if cmds[0].Err != nil || !cmds[0].HasArgs {
				t.Errorf("%q with %q: %+v", body, arg, cmds[0])
				continue
			}
			cmd := exec.Command(sh, "-c", cmds[0].Command)
			cmd.Dir = dir
			if out, err := cmd.Output(); err != nil || string(out) != arg {
				t.Errorf("%q with %q became %q: printed %q %v", body, arg, cmds[0].Command, out, err)
			}
			if os.Remove(bad) == nil {
				t.Errorf("%q with %q became %q, and that ran the argument", body, arg, cmds[0].Command)
			}
		}
		for _, body := range refused {
			if cmds, _ := commandsOf(t, "```!\n"+body+"\n```", arg); cmds[0].Err == nil {
				t.Errorf("%q with %q became %q", body, arg, cmds[0].Command)
			}
		}
	}
	for _, body := range []string{"bash ./x.sh $ARGUMENTS", `python3 tool.py "$ARGUMENTS"`, "jq . $ARGUMENTS", "sed -n 1p '$ARGUMENTS'"} {
		if cmds, _ := commandsOf(t, "!`"+body+"`", "a b"); cmds[0].Err != nil {
			t.Errorf("%q: %v", body, cmds[0].Err)
		}
	}
	if cmds, _ := commandsOf(t, "!`bash \"${ROOT}/x.sh\"` !`bash ${ROOT}/x.sh`", "", "${ROOT}", "/a b/$(touch x)"); cmds[0].Err != nil ||
		!strings.Contains(cmds[0].Command, `'/a b/$(touch x)'`) || !strings.Contains(cmds[1].Command, `'/a b/$(touch x)'`) {
		t.Errorf("a folder's name is part of the command: %+v", cmds)
	}
}

func TestAllowedToolsRules(t *testing.T) {
	t.Parallel()
	for v, want := range map[string][]string{
		"Bash, Read":                      {"Bash", "Read"},
		"Bash Read":                       {"Bash", "Read"},
		"Bash(gh pr *), Bash(git diff:*)": {"Bash(gh pr *)", "Bash(git diff:*)"},
		`["Bash(gh pr *)", 'Read']`:       {"Bash(gh pr *)", "Read"},
		`Bash("/a b/x.sh" *) Read`:        {`Bash("/a b/x.sh" *)`, "Read"},
		"":                                nil,
	} {
		if got := toolRules(v); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}

// Quoted words are one argument, as in a shell; $ARGUMENTS stays as typed. An
// apostrophe in a word is none, and a quote that does not end is text.
func TestQuotedArguments(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		`"hello world" second`:   `hello world|second`,
		`'hello world' second`:   `hello world|second`,
		`--title="a b" c`:        `--title=a b|c`,
		`"a 'b' \"c" d`:          `a 'b' "c|d`,
		`"" x`:                   `|x`,
		`don't touch what isn't`: `don't|touch`,
		`"open end`:              `"open|end`,
		`C:\dir\x  y`:            `C:\dir\x|y`,
	} {
		if _, text := commandsOf(t, "$0|$1", args); text != want {
			t.Errorf("%s: %q, want %q", args, text, want)
		}
		if _, text := commandsOf(t, "$ARGUMENTS", args); text != args {
			t.Errorf("%s: $ARGUMENTS is %q", args, text)
		}
	}
	cmds, _ := commandsOf(t, "!`printf %s $0`", `"a; touch x" b`)
	if len(cmds) != 1 || cmds[0].Err != nil || cmds[0].Command != "printf %s 'a; touch x'" {
		t.Errorf("%+v", cmds)
	}
}
