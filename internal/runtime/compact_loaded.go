package runtime

import "strings"

// loads notes that the prompt being made has the instructions of a skill or
// command in it, and returns them. Much can stand before them in the end: the
// skills of an agent file, the reminder of plan mode, news from the background.
func (cfg *Config) loads(name, dir, text string) string {
	if text != "" {
		cfg.loaded = append(cfg.loaded, carried{carriedSkill, name, dir, text})
	}
	return text
}

// loadedIn says where the finished prompt has them, without the mark that
// names a typed command. Only what OnlyBash put there counts: a text that looks
// the same in the output of a command does not.
func loadedIn(prompt string, loaded []carried) (parts []CarriedPart) {
	for _, l := range loaded {
		at := strings.LastIndex(prompt, l.text)
		if at < 0 {
			continue
		}
		size := len(l.text)
		if mark := "<command-name>/" + l.name + "</command-name>\n"; strings.HasPrefix(l.text, mark) {
			at, size = at+len(mark), size-len(mark)
		}
		parts = append(parts, CarriedPart{Kind: l.kind, Name: l.name, Dir: l.dir, At: at, Bytes: size})
	}
	return parts
}
