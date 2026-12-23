package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// This file decides whether the arguments of a read-only program keep it
// read-only (card #299): rg --pre=./x runs ./x. The programs of
// harmlessPrograms have no option that starts a program, writes a file or
// loads code. The others have, and take only the options known to be
// harmless. The test has a line for each program and why.

// argument is one word as the shell passes it on.
type argument struct {
	text string // without quotes
	// open is set when the shell may make other or more words of it, which
	// could be options: an unquoted variable, or a glob, braces or any
	// expansion at its start.
	open bool
	// many is open without the case of one whole word in double quotes.
	many bool
	// expands is set when a variable is part of it.
	expands bool
}

// readArguments splits one command into words and leaves out redirections
// and a comment. It is not ok when a quote is open at the end.
func readArguments(s string) (out []argument, ok bool) {
	var w argument
	started, quoted, target := false, false, false
	end := func() {
		if started && !target {
			out = append(out, w)
		}
		if started {
			target = false
		}
		w, started, quoted = argument{}, false, false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			end()
		case c == '#' && !started:
			return out, true
		case c == '<' || c == '>':
			if started && !quoted && strings.Trim(w.text, "0123456789") == "" {
				w, started = argument{}, false // 2> is no word
			}
			end()
			for i+1 < len(s) && strings.IndexByte("<>&", s[i+1]) >= 0 {
				i++
			}
			target = true
		case c == '\\':
			if i++; i == len(s) {
				return nil, false
			}
			if s[i] == '\n' {
				continue
			}
			w.text, started, quoted = w.text+s[i:i+1], true, true
		case c == '\'' || c == '$' && i+1 < len(s) && s[i+1] == '\'':
			ansi := c == '$'
			if ansi {
				w.open = w.open || !started
				w.expands = true
				i++
			}
			started, quoted = true, true
			for i++; i < len(s) && s[i] != '\''; i++ {
				if ansi && s[i] == '\\' && i+1 < len(s) {
					w.text += s[i : i+1]
					i++
				}
				w.text += s[i : i+1]
			}
			if i >= len(s) {
				return nil, false
			}
		case c == '"':
			empty := w.text == ""
			started, quoted = true, true
			for i++; i < len(s) && s[i] != '"'; i++ {
				switch {
				case s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0:
					i++
				case s[i] == '\\' && i+1 < len(s) && s[i+1] == '\n':
					i++
					continue
				case s[i] == '$':
					w.expands = true
					w.open = w.open || empty && w.text == ""
				}
				w.text += s[i : i+1]
			}
			if i >= len(s) {
				return nil, false
			}
		default:
			if c == '$' {
				w.expands = true
				// $? and $# are a number, never more words or an option.
				w.many = w.many || i+1 == len(s) || s[i+1] != '?' && s[i+1] != '#'
			}
			if w.text == "" && strings.IndexByte("*?[{", c) >= 0 {
				w.many = true
			}
			w.open = w.open || w.many
			w.text, started = w.text+s[i:i+1], true
		}
	}
	end()
	return out, true
}

// joinLines leaves out a backslash and the newline behind it, as the shell
// does outside single quotes.
func joinLines(s string) string {
	if !strings.Contains(s, "\\\n") {
		return s
	}
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && quote != '\'' && i+1 < len(s):
			i++
			if s[i] != '\n' {
				b.WriteString(s[i-1 : i+1])
			}
			continue
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// options are the harmless options of a program.
type options struct {
	// flags are letters that may stand together: -la. values are letters
	// whose value follows, in the same word or the next. joined is for git,
	// where the next word is looked at as well.
	flags, values, joined string
	// words are long options without dashes. One that ends in = takes the
	// next word when it has no value of its own.
	words string
	// oneDash is for programs whose long options have one dash: find -name.
	oneDash bool
	// operands is how many words may be no options; -1 is any number.
	operands int
}

// check reports whether all options of args are harmless and gives the words
// that are none, and the values of the given letter or word.
func (o options) check(args []argument, want string) (operands, wanted []argument, ok bool) {
	known := wordSet(o.words)
	last := false // the word before may take this one as its value
	for i := 0; i < len(args); i++ {
		a := args[i]
		// take is the value of an option: the next word when v is empty.
		take := func(name, v string, joined bool) bool {
			w := argument{text: v, expands: a.expands}
			if !joined {
				if i++; i == len(args) || args[i].open {
					return false
				}
				w = args[i]
			}
			if want != "" && strings.Contains(" "+want+" ", " "+name+" ") {
				wanted = append(wanted, w)
			}
			return true
		}
		if a.open {
			return nil, nil, false
		}
		after := last
		last = false
		switch {
		case a.text == "--" && !o.oneDash:
			if after {
				continue // it may be the value of an option
			}
			for _, w := range args[i+1:] {
				if w.open {
					return nil, nil, false
				}
				operands = append(operands, w)
			}
			i = len(args)
		case len(a.text) < 2 || a.text[0] != '-':
			operands = append(operands, a)
		case o.oneDash || strings.HasPrefix(a.text, "--"):
			name, v, joined := strings.Cut(strings.TrimPrefix(a.text[1:], "-"), "=")
			switch {
			case known[name+"="]:
				if !take(name, v, joined) {
					return nil, nil, false
				}
			case known[name]:
				last = !joined
			default:
				return nil, nil, false
			}
		default:
			for j := 1; j < len(a.text); j++ {
				c, rest := a.text[j:j+1], a.text[j+1:]
				if strings.Contains(o.flags, c) {
					continue
				}
				if strings.Contains(o.values, c) {
					if !take(c, rest, rest != "") {
						return nil, nil, false
					}
				} else if strings.Contains(o.joined, c) {
					last = rest == ""
				} else {
					return nil, nil, false
				}
				break
			}
		}
	}
	return operands, wanted, o.operands < 0 || len(operands) <= o.operands
}

func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

const harmlessPrograms = " ls cat head tail wc grep pwd echo printf which whereis type stat du df cut tr diff cmp basename dirname" +
	" realpath readlink whoami id uname printenv true false jq column nl od hexdump md5sum sha256sum sha1sum ps free uptime "

const (
	digits  = "0123456789"
	letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_"
)

// optionsOf has the programs with options that are not harmless, the
// subcommands of git and go as "git log". It is a switch so that nothing is
// built when the program starts.
func optionsOf(program string) (o options, ok bool) {
	o.operands = -1
	switch program {
	case "rg":
		o.flags, o.values = "abcFHhiILlnNopPqSsUuvVwx0.", "ABCdEefgjmMrtT"
		o.words = `files type-list type type-not type-add hidden no-hidden no-ignore no-ignore-vcs no-ignore-parent no-ignore-dot
			no-ignore-global no-ignore-files no-config ignore-case smart-case case-sensitive word-regexp line-regexp fixed-strings
			line-number no-line-number count count-matches files-with-matches files-without-match glob iglob glob-case-insensitive
			context after-context before-context context-separator max-count max-depth maxdepth max-columns max-columns-preview
			max-filesize multiline multiline-dotall pcre2 engine only-matching replace regexp file sort sortr color colors heading
			no-heading with-filename no-filename column no-column json stats trim vimgrep follow invert-match text null null-data
			quiet passthru no-messages threads version help pretty unrestricted byte-offset encoding crlf binary include-zero
			one-file-system debug`
	case "ag":
		o.flags, o.values = "acgiLlnoQsSuUvwH0"+digits, "ABCGm"
		o.words = `hidden ignore ignore-dir ignore-case case-sensitive smart-case literal word-regexp color nocolor heading noheading
			group nogroup break nobreak filename nofilename numbers nonumbers column count files-with-matches files-without-matches
			context after before depth max-count only-matching invert-match file-search-regex follow stats silent vimgrep
			unrestricted all-text all-types skip-vcs-ignores null version help`
	case "sort":
		o.flags, o.values = "bdfghiMnRrVcCmsuz", "ktS"
		o.words = `ignore-leading-blanks dictionary-order ignore-case general-numeric-sort ignore-nonprinting month-sort
			human-numeric-sort numeric-sort random-sort reverse sort version-sort batch-size check debug files0-from key merge stable
			buffer-size field-separator parallel unique zero-terminated version help`
	case "uniq":
		o.flags, o.values, o.operands = "cdDuiz", "fsw", 1 // the second is written
		o.words = "count repeated all-repeated unique group ignore-case zero-terminated skip-fields= skip-chars= check-chars= version help"
	case "xxd":
		o.oneDash, o.operands = true, 1 // the second is written
		o.words = "a autoskip b bits C capitalize d e E EBCDIC i include p ps plain postscript r revert u uppercase v version h help" +
			" c= cols= g= groupsize= l= len= s= seek= skip= o= n= name="
	case "tree":
		// -Lo takes one word for L and one for o, so L has no value here.
		o.flags = "adflxpsughDFqNQrtcUCSnAvJXLPIi" + digits
		o.words = `dirsfirst filesfirst sort noreport gitignore filelimit prune du si inodes device charset matchdirs ignore-case
			metafirst timefmt nolinks version help`
	case "file":
		o.flags, o.values = "bikLhNnprv0lE", "FeP"
		o.words = "brief mime mime-type mime-encoding extension keep-going dereference no-dereference no-pad no-buffer raw separator print0 version help"
	case "less", "more":
		// A number ends inside the word and more letters may follow: -x4.
		o.flags = "aceEfFgGiIJKLmMnNqQrRsSuUVwWX~bhjxyz" + digits
		o.words = "RAW-CONTROL-CHARS raw-control-chars quit-if-one-screen quit-at-eof QUIT-AT-EOF no-init chop-long-lines LINE-NUMBERS line-numbers ignore-case IGNORE-CASE squeeze-blank-lines version help"
	case "date":
		o.flags, o.values = "uRjn", "drvf"
		o.words = "date= reference= file= utc universal rfc-email rfc-2822 rfc-3339 iso-8601 debug resolution version help"
		o.joined = "I" // -Iseconds
	case "hostname":
		o.flags, o.operands = "aAdfiIsy", 0 // an operand sets the name
		o.words = "alias all-fqdns all-ip-addresses domain fqdn long ip-address short yp nis version help"
	case "awk":
		o.values = "Fv"
		o.words = "field-separator= assign= csv posix traditional re-interval characters-as-bytes version help"
	case "sed":
		o.flags, o.values = "nErsuz", "e"
		o.words = "quiet silent regexp-extended expression= separate unbuffered null-data posix debug sandbox version help"
	case "find":
		o.oneDash = true
		o.words = `H L P E X d s x O0 O1 O2 O3 print print0 prune quit ls empty readable writable executable true false depth mount
			xdev follow noleaf daystart nouser nogroup nowarn warn a and o or not ignore_readdir_race noignore_readdir_race
			name= iname= path= ipath= wholename= iwholename= regex= iregex= regextype= type= xtype= size= mtime= atime= ctime= mmin=
			amin= cmin= newer= anewer= cnewer= newermt= newerat= newerct= newermm= perm= user= group= uid= gid= maxdepth= mindepth=
			links= inum= samefile= lname= ilname= fstype= used= flags= printf= version help`
	case "fd":
		o.flags, o.values = "HIusigFaLp0lq1hV", "dteEcSoj"
		o.words = `hidden no-hidden no-ignore no-ignore-vcs no-ignore-parent unrestricted case-sensitive ignore-case glob regex
			fixed-strings absolute-path relative-path list-details follow full-path print0 max-depth min-depth exact-depth type
			extension exclude color size changed-within changed-before owner max-results threads prune strip-cwd-prefix and quiet
			one-file-system show-errors search-path path-separator version help`
	case "git log", "git diff", "git show", "git blame", "git shortlog", "git reflog":
		o.flags, o.joined = "abcdDeEfFghikmNpPqRrstuvwWxyz"+digits, "nUMCBGSLlXI"
		o.words = `oneline graph decorate no-decorate decorate-refs decorate-refs-exclude all branches tags remotes merges no-merges
			first-parent reverse follow patch no-patch patch-with-stat patch-with-raw raw stat numstat shortstat dirstat summary
			compact-summary name-only name-status cached staged merge-base no-index color no-color color-words color-moved
			color-moved-ws word-diff word-diff-regex unified minimal patience histogram diff-algorithm anchored indent-heuristic
			no-indent-heuristic ignore-space-change ignore-all-space ignore-space-at-eol ignore-cr-at-eol ignore-blank-lines
			ignore-matching-lines ignore-submodules submodule function-context find-renames find-copies find-copies-harder no-renames
			rename-empty diff-filter diff-merges remerge-diff no-diff-merges cc full-index binary abbrev no-abbrev abbrev-commit
			no-abbrev-commit no-prefix default-prefix src-prefix dst-prefix line-prefix relative no-relative text exit-code quiet check
			no-ext-diff no-textconv pickaxe-all pickaxe-regex pretty format date since until after before author committer grep
			all-match invert-grep regexp-ignore-case basic-regexp extended-regexp fixed-strings perl-regexp max-count skip
			topo-order date-order author-date-order ancestry-path simplify-by-decoration simplify-merges full-history dense sparse
			boundary left-right left-only right-only cherry cherry-mark cherry-pick not exclude glob walk-reflogs reflog notes
			no-notes parents children source full-diff stdin no-walk no-color-moved output-indicator-new output-indicator-old
			output-indicator-context numbered email group base ours theirs porcelain line-porcelain incremental root show-stats
			show-name show-number show-email score-debug ignore-rev ignore-revs-file date-format encoding expand-tabs no-expand-tabs
			clear-decorations use-mailmap no-mailmap mailmap max-parents min-parents no-min-parents no-max-parents`
	case "git grep":
		o.flags, o.joined = "viwaIrEGFPnhHlLzcoWpqt"+digits, "ABCemf"
		o.words = `cached no-index untracked no-exclude-standard exclude-standard recurse-submodules invert-match ignore-case word-regexp
			text no-textconv max-depth recursive no-recursive extended-regexp basic-regexp fixed-strings perl-regexp line-number column
			full-name files-with-matches name-only files-without-match null only-matching count color no-color break heading
			show-function context after-context before-context function-context max-count threads and or not all-match quiet`
	case "git cat-file":
		o.flags = "ptse"
		o.words = "batch batch-check batch-command batch-all-objects unordered buffer allow-unknown-type follow-symlinks"
	case "git branch":
		o.flags, o.operands = "varl", 0
		o.words = "list all remotes verbose show-current"
	case "git tag":
		o.flags, o.operands = "l", 0
		o.words = "list"
	case "git remote":
		o.flags, o.operands = "v", 0
		o.words = "verbose"
	case "git worktree":
		o.flags, o.operands = "vz", 1 // list
		o.words = "verbose porcelain"
	case "go doc":
		o.oneDash, o.words = true, "all c cmd short src u ex"
	case "go list":
		o.oneDash, o.words = true, "e json deps test find m f= tags="
	case "go version":
		o.oneDash, o.words = true, "m v json"
	case "go env":
		o.oneDash, o.words = true, "json changed"
	case "go vet":
		o.oneDash = true
		o.words = `v n x json c= tags= asmdecl assign atomic bools buildtag composites copylocks errorsas httpresponse loopclosure
			lostcancel nilfunc printf shift stdmethods structtag tests unmarshal unreachable unsafeptr unusedresult`
	default:
		return o, false
	}
	return o, true
}

var (
	xxdNumber = lazyregexp.New(`^-([cglso])([+-]?(0x)?[0-9a-fA-F]+)$`)
	awkRuns   = lazyregexp.New(`system[\s\\]*\(|/inet|@[\s\\]*(load|include|namespace)|@[\s\\]*[A-Za-z_][A-Za-z0-9_:]*[\s\\]*\(`)
	goSetting = lazyregexp.New(`^[A-Z][A-Z0-9_]*$`)
)

// readOnlyArguments reports whether a read-only program, by its plain name,
// only reads with these arguments.
func readOnlyArguments(program string, args []argument) bool {
	if strings.Contains(harmlessPrograms, " "+program+" ") {
		return true
	}
	switch program {
	case "test":
		return readOnlyTest(args)
	case "[":
		return len(args) > 0 && args[len(args)-1].text == "]" && readOnlyTest(args[:len(args)-1])
	case "env":
		return len(args) == 0 // env CMD runs CMD
	case "git", "go":
		if len(args) == 0 || args[0].open {
			return false
		}
		program += " " + args[0].text
		args = args[1:]
		switch program {
		case "git status", "git rev-parse", "git ls-files", "git describe", "git ls-tree":
			return true
		case "git config":
			return readsGitConfig(args)
		}
	case "xxd":
		for i, a := range args {
			if m := xxdNumber.FindStringSubmatch(a.text); m != nil {
				args = append(append(append([]argument{}, args[:i]...), argument{text: "-" + m[1] + "=" + m[2]}), args[i+1:]...)
			}
		}
	}
	o, ok := optionsOf(program)
	if !ok {
		return false
	}
	operands, scripts, ok := o.check(args, "e expression")
	if !ok {
		return false
	}
	switch program {
	case "less", "more":
		for _, w := range operands {
			if strings.HasPrefix(w.text, "+") && strings.Trim(w.text[1:], digits) != "" {
				return false // +!command
			}
		}
	case "date":
		for _, w := range operands {
			if !strings.HasPrefix(w.text, "+") {
				return false // it sets the clock
			}
		}
	case "awk":
		for _, w := range args {
			if w.expands || awkRuns.MatchString(w.text) || strings.Contains(strings.ReplaceAll(w.text, "||", ""), "|") {
				return false
			}
		}
	case "sed":
		if len(scripts) == 0 && len(operands) > 0 {
			scripts = operands[:1]
		}
		for _, w := range scripts {
			if w.expands || !readOnlySed(w.text) {
				return false
			}
		}
	case "git reflog":
		if len(operands) > 0 && operands[0].text != "show" && operands[0].text != "list" && operands[0].text != "exists" && !strings.HasPrefix(operands[0].text, "HEAD") {
			return false // expire, delete …
		}
	case "git worktree":
		return len(operands) == 1 && operands[0].text == "list"
	case "go env":
		for _, w := range operands {
			if !goSetting.MatchString(w.text) {
				return false
			}
		}
	}
	return true
}

const (
	testsOne = " -a -b -c -d -e -f -g -h -k -n -o -p -r -s -t -u -w -x -z -G -L -N -O -S "
	testsTwo = " = == != < > -eq -ne -lt -le -gt -ge -nt -ot -ef "
)

// readOnlyTest reports whether test has no -v, which in bash runs what is in
// the subscript of the name behind it: test -v 'a[$(./x)]'. A variable may
// be -v unless its place says that it is only compared.
func readOnlyTest(args []argument) bool {
	expands := false
	for _, a := range args {
		if a.many || strings.Contains(a.text, "$(") || strings.Contains(a.text, "`") {
			return false
		}
		expands = expands || a.expands
	}
	is := func(i int, words string) bool {
		return !args[i].expands && strings.Contains(words, " "+args[i].text+" ")
	}
	if len(args) == 3 && is(1, testsTwo) {
		return true
	}
	if len(args) > 1 && is(0, " ! ") {
		return readOnlyTest(args[1:])
	}
	if !expands {
		return !slices.ContainsFunc(args, func(a argument) bool {
			// A file called -v makes -v of -?.
			return a.text == "-v" || a.text == "-R" || strings.HasPrefix(a.text, "-") && strings.ContainsAny(a.text, "*?[{")
		})
	}
	return len(args) < 2 || len(args) == 2 && is(0, testsOne)
}

// readsGitConfig wants the word that says to read before any name: git
// config NAME VALUE --get sets NAME.
func readsGitConfig(args []argument) bool {
	reads := false
	for _, a := range args {
		if a.open {
			return false
		}
		name, _, _ := strings.Cut(a.text, "=")
		switch name {
		case "--get", "--get-all", "--get-regexp", "--get-urlmatch", "--list", "-l":
			reads = true
		case "--global", "--local", "--system", "--worktree", "--show-origin", "--show-scope", "--name-only", "--null", "-z",
			"--includes", "--no-includes", "--type", "--bool", "--int", "--path":
		default:
			if strings.HasPrefix(name, "-") {
				return false
			}
			return reads
		}
	}
	return reads
}

// readOnlySed reports whether a sed script has only commands that change the
// text on its way: not e, w or s///e and s///w, nor what is not understood.
func readOnlySed(s string) bool {
	// until reads to the next delimiter. A bracket left open could hold it,
	// and a newline ends what sed reads there.
	until := func(delim byte) bool {
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '\n':
				return false
			case delim:
				part := s[:i]
				s = s[i+1:]
				return strings.LastIndexByte(part, '[') <= strings.LastIndexByte(part, ']')
			}
		}
		return false
	}
	for depth := 0; ; {
		s = strings.TrimLeft(s, " \t\n;") // commands end there
		// addresses: 1,5 $ /a/ \,a, 0~3 +2 !
		for s != "" && strings.IndexByte(" \t0123456789,$~+!/\\", s[0]) >= 0 {
			c := s[0]
			s = s[1:]
			if c == '\\' {
				if s == "" {
					return false
				}
				c, s = s[0], s[1:]
				if c == '\n' || c >= 0x80 {
					return false
				}
			} else if c != '/' {
				continue
			}
			if !until(c) {
				return false
			}
			s = strings.TrimLeft(s, "IM")
		}
		if s == "" {
			return depth == 0
		}
		c := s[0]
		s = s[1:]
		switch c {
		case '{':
			depth++
			continue
		case '}':
			depth--
		case '#', 'a', 'i', 'c', 'r', 'R':
			// Text or a file to read, to the end of the line. Text that goes
			// on after a backslash is looked at as if it were commands.
			_, s, _ = strings.Cut(s, "\n")
			continue
		case ':', 'b', 't', 'T':
			s = strings.TrimLeft(strings.TrimLeft(strings.TrimLeft(s, " \t"), letters+digits), " \t")
		case 'p', 'd', 'D', 'g', 'G', 'h', 'H', 'n', 'N', 'x', '=', 'l', 'q', 'Q', 'F', 'z':
			s = strings.TrimLeft(s, " \t"+digits)
		case 's', 'y':
			if s == "" || s[0] == '\\' || s[0] == '\n' || s[0] >= 0x80 {
				return false
			}
			delim := s[0]
			s = s[1:]
			if !until(delim) || !until(delim) {
				return false
			}
			if c == 's' {
				s = strings.TrimLeft(s, "gpIiMm"+digits)
			}
			s = strings.TrimLeft(s, " \t")
		default:
			return false
		}
		if s = strings.TrimLeft(s, " \t"); s != "" && strings.IndexByte("};\n#", s[0]) < 0 {
			return false
		}
	}
}
