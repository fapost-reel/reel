package verify

// A changed library with no test of its own narrows to the tests of those who call the functions the
// change edited (Jig's profiles/shell.ts). The full set stands beside what was found wherever a
// caller may be out of sight, and alone where it cannot be told what was edited.

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	shellDef = regexp.MustCompile(`^(?:function[ \t]+([A-Za-z_][\w:.-]*)(?:[ \t]*\(\))?|([A-Za-z_][\w:.-]*)[ \t]*\(\))[ \t]*\{`)
	// shellLooks is a definition written in whatever way.
	shellLooks   = regexp.MustCompile(`^[ \t]*(?:function[ \t]+\S|[^\s=#$"'()]+[ \t]*\(\))`)
	shellOneLine = regexp.MustCompile(`\{.*\}[ \t\r]*(?:#.*)?$`)

	// What runs or finds a function without naming it: a list of the functions, a command from a
	// variable, in the library, and a name put together on the way.
	shellListing  = regexp.MustCompile(`\bcompgen\b|\b(?:declare|typeset)[ \t]+-[A-Za-z]*[fF]\b`)
	shellVariable = regexp.MustCompile(`\beval\b|(?:^|[;&|({)!]|\b(?:then|do|else|elif|exec|command|builtin|if|while|until|time|nohup|xargs|env|sudo)\b)[ \t]*(?:\w+=\S*[ \t]+)*"?\$\{?[!\w@*]`)
	shellStart    = regexp.MustCompile(`([\w:.-]+)\$[\w@*{(]`)
	shellEnd      = regexp.MustCompile(`(?:\$\{[^}]*\}|\$\([^)]*\)|\$[0-9@*])([\w:.-]+)`)
	shellGlued    = regexp.MustCompile(`\$(\w+)"`)
	shellSource   = regexp.MustCompile(`(?:\bsource|(?:^|[\s;&|({!])\.)[ \t]+([^;&|]*)`)
	shellFirst    = regexp.MustCompile(`^#!.*sh\b`)
)

// function is a function of a script, by its first and last line from 0.
type function struct {
	name        string
	first, last int
}

// functions are the top-level functions of a script. ok is false for one written another way than
// from the first column to a } there, and for one inside another.
func functions(lines []string) (out []function, ok bool) {
	ok = true
	open := false
	for i, text := range lines {
		def := shellDef.FindStringSubmatch(text)
		switch {
		case def != nil && !open:
			out = append(out, function{def[1] + def[2], i, i})
			open = !shellOneLine.MatchString(text)
		case def != nil || shellLooks.MatchString(text):
			ok = false
		case strings.HasPrefix(text, "}"):
			ok = ok && open
			if open {
				out[len(out)-1].last, open = i, false
			}
		}
	}
	return out, ok && !open
}

// at is the function a line belongs to, "" for none.
func at(all []function, line int) string {
	for _, f := range all {
		if line >= f.first && line <= f.last {
			return f.name
		}
	}
	return ""
}

func comment(line string) bool {
	line = strings.TrimSpace(line)
	return line == "" || strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#!")
}

// plainLines says that a line of # or a blank one among these is no part of a text or a command.
func plainLines(lines []string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool {
		return strings.Contains(l, "<<") || strings.HasSuffix(l, `\`) || strings.Count(l, `"`)%2 != 0 || strings.Count(l, "'")%2 != 0
	})
}

func sameCode(was, is []string) bool {
	if plainLines(was) && plainLines(is) {
		was, is = slices.DeleteFunc(slices.Clone(was), comment), slices.DeleteFunc(slices.Clone(is), comment)
	}
	return slices.Equal(was, is)
}

// pieces are the lines of each function of a script, and under "" the rest, where a mark stands for
// a function: one that moved changes the rest.
func pieces(text string) (map[string][]string, bool) {
	lines := strings.Split(text, "\n")
	all, ok := functions(lines)
	out := map[string][]string{"": nil}
	next := 0
	for _, f := range all {
		if _, twice := out[f.name]; twice {
			return nil, false
		}
		out[""] = append(append(out[""], lines[next:f.first]...), "\x00"+f.name)
		out[f.name], next = lines[f.first:f.last+1], f.last+1
	}
	out[""] = append(out[""], lines[next:]...)
	return out, ok
}

// editedFunctions are those whose code differs. ok is false when anything else does, or a function
// is new or gone.
func editedFunctions(was, is string) (out []string, ok bool) {
	before, one := pieces(was)
	after, two := pieces(is)
	if !one || !two || len(before) != len(after) || !sameCode(before[""], after[""]) {
		return nil, false
	}
	for _, name := range slices.Sorted(maps.Keys(after)) {
		old, had := before[name]
		if !had {
			return nil, false
		}
		if name != "" && !sameCode(old, after[name]) {
			out = append(out, name)
		}
	}
	return out, true
}

// sourcesUnnamed says that the line reads a file whose name a variable gives.
func sourcesUnnamed(line string) bool {
	for _, m := range shellSource.FindAllStringSubmatch(line, -1) {
		arg, _, _ := strings.Cut(m[1], " #")
		arg = strings.NewReplacer(`"`, "", "'", "").Replace(arg)
		words := strings.Fields(arg[strings.LastIndex(arg, "/")+1:])
		if len(words) > 0 && strings.ContainsAny(words[0], "$`") {
			return true
		}
	}
	return false
}

func inWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// buildsName says that the line puts a name together that may be this one.
func buildsName(line, name string) bool {
	line = shellGlued.ReplaceAllString(line, "$${$1}")
	line = strings.NewReplacer(`"`, "", "'", "").Replace(line)
	for _, m := range shellStart.FindAllStringSubmatch(line, -1) {
		// The start may stand behind something else, as in ${a:-cmd_$x}.
		for i := 1; i <= len(name); i++ {
			if before, ok := strings.CutSuffix(m[1], name[:i]); ok && (before == "" || !inWord(before[len(before)-1])) {
				return true
			}
		}
	}
	for _, m := range shellEnd.FindAllStringSubmatch(line, -1) {
		for i := range name {
			if after, ok := strings.CutPrefix(m[1], name[i:]); ok && (after == "" || !inWord(after[0])) {
				return true
			}
		}
	}
	return false
}

// callers are the filters of tests/run.sh that the edit of a library asks for.
func (c *checks) callers(s *scope, library string) []string {
	files := c.req.Main.Files()
	if link, ok := files[library]; !ok || link || c.files[library] {
		return []string{all}
	}
	was, err := c.req.Main.Read(library)
	if err != nil {
		return []string{all}
	}
	is, err := c.tree.Read(library)
	if err != nil {
		return []string{all}
	}
	edited, ok := editedFunctions(string(was), string(is))
	if !ok {
		return []string{all}
	}
	if len(edited) == 0 {
		return nil
	}
	unseen := false
	texts, tests := map[string][]string{}, map[string][]string{}
	for file, link := range c.files {
		// More than what is linted: a caller may be of another shell, or be started with an option.
		if link || !strings.HasSuffix(file, ".sh") && !strings.HasSuffix(file, ".bash") && !shellFirst.MatchString(c.tree.Shebang(file)) {
			continue
		}
		text, err := c.tree.Read(file)
		if err != nil {
			unseen = true
			continue
		}
		lines := strings.Split(string(text), "\n")
		code := slices.DeleteFunc(slices.Clone(lines), comment)
		if strings.HasPrefix(file, "tests/") {
			tests[file] = code
			continue
		}
		texts[file] = lines
		unseen = unseen || slices.ContainsFunc(code, func(l string) bool {
			return shellListing.MatchString(l) || sourcesUnnamed(l) || file == library && shellVariable.MatchString(l)
		})
	}

	var filters []string
	found := map[string]bool{}
	for _, name := range edited {
		// The names that lead to this one grow until no function adds another.
		names, reached := []string{name}, false
		for i := 0; i < len(names); i++ {
			word := regexp.MustCompile(`(?:^|\W)` + regexp.QuoteMeta(names[i]) + `(?:\W|$)`)
			for file, lines := range texts {
				defined, parsed := functions(lines)
				for n, line := range lines {
					if comment(line) {
						continue
					}
					unseen = unseen || buildsName(line, names[i])
					if !word.MatchString(line) {
						continue
					}
					in := at(defined, n)
					switch {
					case in == "":
						// The library runs it itself, whoever reads the library.
						unseen = unseen || file == library
					case !slices.Contains(names, in):
						names = append(names, in)
					}
					unseen = unseen || !parsed
					if file != library {
						found[file], reached = true, true
					}
				}
			}
			for file, code := range tests {
				if !slices.ContainsFunc(code, word.MatchString) {
					continue
				}
				// A test of tests/run.sh is one of its own; another helps who knows whom.
				if base, ok := strings.CutSuffix(path.Base(file), ".t.sh"); ok && path.Dir(file) == "tests" {
					filters = append(filters, base+"::")
				} else {
					unseen = true
				}
			}
		}
		unseen = unseen || !reached
	}
	for _, file := range slices.Sorted(maps.Keys(found)) {
		words := "?"
		if s.text != "" {
			words = decide(s.text, []string{file})[0].words
		}
		switch words {
		case "?":
			filters = append(filters, c.shellTests(file)...)
		case "-":
		default:
			filters = append(filters, strings.Fields(words)...)
		}
	}
	if unseen {
		filters = append(filters, all)
	}
	return filters
}

// shellReaches is what a changed path asks of tests/run.sh, a library through who calls it.
func (c *checks) shellReaches(s *scope) func(string) []string {
	return func(name string) []string {
		out := c.shellTests(name)
		if c.req.Main != nil && slices.Equal(out, []string{all}) && strings.HasSuffix(name, ".sh") && !strings.HasPrefix(name, "tests/") {
			return c.callers(s, name)
		}
		return out
	}
}
