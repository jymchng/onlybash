package plugins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// Monitor is one entry of monitors/monitors.json.
type Monitor struct {
	Name, Description string
	// Command is a line for the shell, as written: Vars are the variables that
	// the shell knows, which are not in the program's environment.
	Command string
	Vars    map[string]string
	// Skill is the skill whose first use starts it, with the plugin's name;
	// "" for the start of the conversation.
	Skill string
}

const (
	monitorFile = "monitors/monitors.json"
	onSkill     = "on-skill-invoke:"
	binDir      = "bin"
)

// programs reads what card #445 added: the monitors, and the files of bin/. An
// approval from before did not show them.
func (l *loader) programs(monitors json.RawMessage, unseen bool) {
	if set(monitors) {
		l.monitors(monitors)
	} else if l.t.has(monitorFile) {
		l.monitors(json.RawMessage(`"./` + monitorFile + `"`))
	}
	for _, f := range l.t.paths() {
		if path.Dir(f) == binDir {
			l.p.Programs = append(l.p.Programs, path.Base(f))
		}
	}
	if unseen && len(l.p.Monitors)+len(l.p.Programs) > 0 {
		l.p.Monitors, l.p.Programs = nil, nil
		l.problem("its monitors and the programs in bin/ are not used: you approved it before OnlyBash had them; look at it with: onlybash plugin update %s", l.p.ID)
	}
}

func (l *loader) monitors(raw json.RawMessage) {
	where := "monitors"
	var file string
	if json.Unmarshal(raw, &file) == nil {
		f, ok := l.path(where, file)
		if !ok {
			return
		}
		data, err := l.t.read(f)
		if err != nil {
			l.problem("%v", err)
			return
		}
		where, raw = f, data
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		l.problem("%s: want a list of monitors: %v", where, err)
		return
	}
	names := map[string]bool{}
	for i, x := range list {
		var m struct {
			_ [0]func() // no code to compare two

			Name, Command, Description, When string
		}
		d := json.NewDecoder(bytes.NewReader(x))
		d.DisallowUnknownFields()
		err, why := d.Decode(&m), ""
		skill, waits := strings.CutPrefix(m.When, onSkill)
		switch {
		case err != nil:
			why = err.Error()
		case !ValidName(m.Name):
			why = "it needs a name of letters, digits, '.', '_' and '-'"
		case strings.TrimSpace(m.Command) == "":
			why = "it has no command"
		case strings.TrimSpace(m.Description) == "":
			why = "it has no description"
		case waits && skill == "" || !waits && m.When != "" && m.When != "always":
			why = "when is \"always\" or \"" + onSkill + "SKILL\", not \"" + m.When + "\""
		case leftoverRE.MatchString(m.Command):
			why = "its command names an option; a shell would read the value as code"
		case names[m.Name]:
			why = "the name is there twice"
		}
		if why != "" {
			l.problem("%s: monitor %d %q is not started: %s", where, i+1, m.Name, why)
			continue
		}
		names[m.Name] = true
		if !waits {
			skill = ""
		} else {
			skill = l.p.Name + ":" + strings.TrimPrefix(skill, l.p.Name+":")
		}
		l.p.Monitors = append(l.p.Monitors, Monitor{Name: m.Name, Description: m.Description, Command: m.Command, Vars: l.vars, Skill: skill})
	}
}

// Bin is the folder of its Programs.
func (p *Plugin) Bin() string { return filepath.Join(p.Root, binDir) }

func (p *Plugin) programLines(say func(string) string) (out []string) {
	for _, m := range p.Monitors {
		if m.Skill != "" {
			out = append(out, fmt.Sprintf(say("monitor %s, from the first use of /%s: runs %s"), Clean(m.Name), Clean(m.Skill), Clean(m.Command)))
		} else {
			out = append(out, fmt.Sprintf(say("monitor %s, from the start of a conversation: runs %s"), Clean(m.Name), Clean(m.Command)))
		}
	}
	for _, f := range p.Programs {
		out = append(out, fmt.Sprintf(say("program for the agent's commands: %s"), Clean(f)))
	}
	return out
}
