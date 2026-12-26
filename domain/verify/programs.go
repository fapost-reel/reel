package verify

// What version of a program the project's own files ask for, and whether the one the sandbox finds is it.
// It is asked before a run starts. A condition that is not understood asks for nothing: a run is never
// held by a doubt.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// ProgramFiles are the files of a commit that Programs reads beside the manifests of the profiles.
	ProgramFiles = []string{"package.json", ".nvmrc", ".node-version", "composer.json", ".python-version"}
	// ProgramLocks are those whose names alone say something.
	ProgramLocks = nodeLocks
)

// wantsLimit is how many characters of a project's condition a person is shown.
const wantsLimit = 60

// programNames are the programs as a person calls them.
var programNames = map[string]string{"node": "Node", "php": "PHP", "python3": "Python"}

// Asked is a version of a program that a file of the project names.
type Asked struct {
	// Program is the name it is started by.
	Program string
	// Where names the file, with its field, and Wants is what stands there.
	Where, Wants string
	// Needed says that a check starts the program for certain, so that no run can pass without it.
	Needed bool

	ranges []versions
	// pinned says that the file names the version people work with, and not the oldest that will do.
	pinned bool
	// npm says that npm runs the scripts: it comes with Node, while pnpm and yarn may be there without one.
	npm bool
	// doubt says that a file of the project names a version of this program that is not understood.
	doubt bool
}

// version is major, minor and patch.
type version [3]int

func (v version) compare(o version) int { return slices.Compare(v[:], o[:]) }

func (v version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// versions are those from the first one up to, and without, the second.
type versions struct{ from, to version }

var endless = version{math.MaxInt, 0, 0}

func (r versions) holds(v version) bool { return v.compare(r.from) >= 0 && v.compare(r.to) < 0 }

// Programs are the versions the project's files name, none where they name none that is understood.
// Those of one program stand together, Node's first, then PHP's and Python's.
func Programs(profiles []string, tree Tree) ([]Asked, error) {
	c := &checks{req: Request{Profiles: profiles}, files: tree.Files(), tree: tree}
	doubt, texts := map[string]bool{}, map[string]string{}
	for _, name := range ProgramFiles {
		// A link leads who knows where.
		link, there := c.files[name]
		program := "node"
		switch name {
		case "composer.json":
			program = "php"
		case ".python-version":
			program = "python3"
		}
		doubt[program] = doubt[program] || link
		if !there || link {
			continue
		}
		text, err := tree.Read(name)
		if err != nil {
			return nil, err
		}
		texts[name] = string(text)
	}
	var out []Asked
	add := func(program, where, wants string, read func(string) []versions, pinned bool) {
		wants = strings.Join(strings.Fields(wants), " ")
		ranges := read(wants)
		doubt[program] = doubt[program] || wants != "" && len(ranges) == 0
		if len(ranges) > 0 {
			if all := []rune(wants); len(all) > wantsLimit {
				wants = string(all[:wantsLimit]) + "…"
			}
			out = append(out, Asked{Program: program, Where: where, Wants: wants, ranges: ranges, pinned: pinned})
		}
	}
	// stated is the string at a key of an object of a manifest, "" where there is none.
	stated := func(program, name, object, key string) string {
		var manifest map[string]json.RawMessage
		var values map[string]json.RawMessage
		var value string
		text := texts[name]
		if text == "" {
			return ""
		}
		err := json.Unmarshal([]byte(text), &manifest)
		if err == nil && manifest[object] != nil {
			err = json.Unmarshal(manifest[object], &values)
		}
		if err == nil && values[key] != nil {
			err = json.Unmarshal(values[key], &value)
		}
		// What stands there in another shape may name a version too.
		doubt[program] = doubt[program] || err != nil
		return value
	}
	add("node", "engines.node in package.json", stated("node", "package.json", "engines", "node"), npmConditions, false)
	for _, name := range []string{".nvmrc", ".node-version"} {
		add("node", name, firstWords(texts[name]), pin, true)
	}
	add("php", "require.php in composer.json", stated("php", "composer.json", "require", "php"), composerConditions, false)
	add("python3", ".python-version", firstWords(texts[".python-version"]), pythonPin, false)
	if len(out) == 0 {
		return nil, nil
	}
	needed := map[string]bool{}
	var err error
	if needed["node"], err = c.startsNode(texts["package.json"]); err != nil {
		return nil, err
	}
	if needed["php"], err = c.startsPHP(texts["composer.json"]); err != nil {
		return nil, err
	}
	npm := c.manager(texts["package.json"]) == "npm"
	for i := range out {
		program := out[i].Program
		out[i].Needed, out[i].doubt, out[i].npm = needed[program], doubt[program], npm && program == "node"
	}
	return out, nil
}

// ByProgram parts what Programs gave into what is asked of each program, in the same order.
func ByProgram(asked []Asked) (out [][]Asked) {
	for from := 0; from < len(asked); {
		to := from + 1
		for to < len(asked) && asked[to].Program == asked[from].Program {
			to++
		}
		out = append(out, asked[from:to])
		from = to
	}
	return out
}

// startsNode says that a check of the profile node starts Node for certain: one of its scripts is there.
// Bun runs scripts without a Node, and a command of the project's own may start anything.
func (c *checks) startsNode(manifest string) (bool, error) {
	if c.manager(manifest) == "bun" {
		return false, nil
	}
	scripts := map[string]string{"tests": "test", "lint": "lint", "typecheck": "typecheck"}
	return c.starts("node", []string{"tests", "lint", "typecheck"},
		func(role string) bool { return declares(manifest, scripts[role]) },
		func(string) bool { return false })
}

// startsPHP says that a check of the profile php starts PHP for certain: composer.json names the
// program the check runs by. A layer such as laravel may change the words of its command, which still
// starts PHP when it begins with it.
func (c *checks) startsPHP(manifest string) (bool, error) {
	asked := required(manifest, "require", "require-dev")
	packages := map[string][]string{
		"tests": {"phpunit/phpunit", "pestphp/pest"}, "static": {"phpstan/phpstan", "larastan/larastan"}, "style": {"laravel/pint"},
	}
	return c.starts("php", []string{"tests", "static", "style"},
		func(role string) bool {
			return slices.ContainsFunc(packages[role], func(p string) bool { return asked[p] })
		},
		func(command string) bool {
			words := strings.Fields(command)
			return len(words) > 0 && words[0] == "php"
		})
}

// starts says that one of the roles of a profile starts its program for certain: the profile is one of
// the stack's and runs by Reel's own module, the project has what the check needs, no layer drops it or
// gives it a command that may start something else, and no other profile covers it.
func (c *checks) starts(profile string, roles []string, has func(role string) bool, runs func(command string) bool) (bool, error) {
	stack, broken, err := c.stacked()
	if err != nil || stack == nil || len(broken) > 0 || !slices.Contains(stack.order, profile) {
		return false, err
	}
	c.stack = stack
	p := stack.of[profile]
	if !p.there || p.linked || p.script {
		return false, nil
	}
	rows, bad := c.table(profile, p)
	if bad != "" {
		return false, nil
	}
	for _, role := range roles {
		others := slices.ContainsFunc(rows, func(r row) bool {
			return r.role == role && (r.field == "drop" || r.field == "command" && !runs(r.value))
		}) || slices.ContainsFunc(stack.order, func(name string) bool { return stack.mayCover(name, profile, role) })
		if !others && has(role) {
			return true, nil
		}
	}
	return false, nil
}

// mayCover says that a line of the profile's covers: leads to the check of another one, itself or
// through a layer. Whether it holds depends on the change and on files that are not read here.
func (s *stack) mayCover(by, profile, role string) bool {
	return slices.ContainsFunc(s.of[by].list("covers"), func(item string) bool {
		named, covered, _ := strings.Cut(item, ":")
		return covered == role && (named == profile || s.owner(role, s.chain(named)) == profile)
	})
}

// firstWords is the first line of a file that says something, without its comment.
func firstWords(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

var (
	plainVersion = regexp.MustCompile(`^v?(\d{1,9})(?:\.(\d{1,9}))?(?:\.(\d{1,9}))?$`)
	// saidVersion is what a program answers, at the beginning of its line: a warning before it may hold
	// numbers of its own.
	saidVersion = regexp.MustCompile(`^(?:PHP |Python )?v?(\d{1,9})\.(\d{1,9})\.(\d{1,9})`)
	// condition is one comparator of npm's ranges, and of Composer's.
	condition = regexp.MustCompile(`^(>=|<=|>|<|=|\^|~>|~)?v?(\d{1,9}|[xX*])(?:\.(\d{1,9}|[xX*]))?(?:\.(\d{1,9}|[xX*]))?$`)
	afterSign = regexp.MustCompile(`([<>=^~]) +`)
	hyphen    = regexp.MustCompile(`^(\S+) - (\S+)$`)
	orSides   = regexp.MustCompile(`\|\|?`)
)

// pin reads the version a file of a version manager names. Another one of the same major version, no
// older, is taken for it.
func pin(text string) []versions {
	m := plainVersion.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	v, _ := numbers(m[1:])
	return []versions{{v, version{v[0] + 1, 0, 0}}}
}

// pythonPin reads the version of a .python-version: another one of the same minor version, or of the
// major one where that is all it names, no older.
func pythonPin(text string) []versions {
	m := plainVersion.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	v, given := numbers(m[1:])
	return []versions{{v, v.next(min(given, 2))}}
}

// The two grammars of a range. Composer's differs from npm's where "|" stands alone, a comma joins, and
// a tilde, a bare version, ">" and "<=" take other versions.
func npmConditions(text string) []versions      { return conditions(text, false) }
func composerConditions(text string) []versions { return conditions(text, true) }

// conditions reads a range, one element for each of its alternatives, nil when any of it is not understood.
func conditions(text string, composer bool) []versions {
	if text == "" {
		return nil
	}
	sides := strings.Split(text, "||")
	if composer {
		sides = orSides.Split(text, -1)
	}
	var out []versions
	for _, side := range sides {
		side = strings.TrimSpace(side)
		parts, of := []string(nil), composer
		if m := hyphen.FindStringSubmatch(side); m != nil {
			// Both ends of "a - b" are npm's in both grammars: up to the last version b stands for.
			parts, of = []string{">=" + m[1], "<=" + m[2]}, false
		} else {
			if composer {
				side = strings.ReplaceAll(side, ",", " ")
			}
			parts = strings.Fields(afterSign.ReplaceAllString(side, "$1"))
		}
		// An empty alternative of Composer's is a mistake in it, while npm takes it for any version.
		if composer && len(parts) == 0 {
			return nil
		}
		all := versions{version{}, endless}
		for _, part := range parts {
			one, ok := comparator(part, of)
			if !ok {
				return nil
			}
			if one.from.compare(all.from) > 0 {
				all.from = one.from
			}
			if one.to.compare(all.to) < 0 {
				all.to = one.to
			}
		}
		out = append(out, all)
	}
	return out
}

func comparator(text string, composer bool) (versions, bool) {
	m := condition.FindStringSubmatch(text)
	if m == nil {
		return versions{}, false
	}
	v, given := numbers(m[2:])
	// A wildcard ends the numbers that are given.
	wild := given < len(slices.DeleteFunc(slices.Clone(m[2:]), func(part string) bool { return part == "" }))
	if composer && (wild && m[1] != "" || m[1] == "~>") {
		return versions{}, false
	}
	if given == 0 {
		return versions{version{}, endless}, true
	}
	// Composer fills a version with zeros where npm takes all that begin with it.
	whole := given
	if composer {
		whole = 3
	}
	switch m[1] {
	case ">=":
		return versions{v, endless}, true
	case ">":
		return versions{v.next(whole), endless}, true
	case "<":
		return versions{version{}, v}, true
	case "<=":
		return versions{version{}, v.next(whole)}, true
	case "~", "~>":
		if composer {
			return versions{v, v.next(max(given-1, 1))}, true
		}
		return versions{v, v.next(min(given, 2))}, true
	case "^":
		// The first number that is not zero stays, or the last one given.
		first := 1 + slices.IndexFunc(v[:], func(n int) bool { return n > 0 })
		if first == 0 {
			first = given
		}
		return versions{v, v.next(min(first, given))}, true
	}
	if wild {
		whole = given
	}
	return versions{v, v.next(whole)}, true
}

// numbers are those of a version and how many of them are given: an x ends them.
func numbers(parts []string) (v version, given int) {
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			break
		}
		v[i], given = n, i+1
	}
	return v, given
}

// next is the first version after all that begin with the first n numbers of v.
func (v version) next(n int) version {
	var out version
	copy(out[:], v[:n])
	out[n-1]++
	return out
}

// Unmet says which version the project asks of one program and the sandbox does not find, "" when all
// is well or what the program said is no version. held says that no run can pass as it is: a check needs
// the program, and there is none or it is older than anything the project asks for. said is what the
// program answered. narrowed says that the checks run only what a change reaches, which may be nothing that starts the
// program; without Node an npm that is not there blocks them all the same.
func Unmet(asked []Asked, said string, found, narrowed bool) (line string, held bool) {
	if len(asked) == 0 {
		return "", false
	}
	if !found {
		return asked[0].unmet("none"), asked[0].Needed && (!narrowed || asked[0].npm)
	}
	m := saidVersion.FindStringSubmatch(said)
	if m == nil {
		return "", false
	}
	has, _ := numbers(m[1:])
	other := slices.IndexFunc(asked, func(a Asked) bool {
		return !slices.ContainsFunc(a.ranges, func(r versions) bool { return r.holds(has) })
	})
	if other < 0 {
		return "", false
	}
	held = !narrowed && !slices.ContainsFunc(asked, func(a Asked) bool { return !a.Needed || a.doubt || !a.older(has) })
	return asked[other].unmet(has.String()), held
}

// older says that a version is below everything that is asked for, and for a pinned one of an older major version.
func (a Asked) older(v version) bool {
	return !slices.ContainsFunc(a.ranges, func(r versions) bool {
		return v.compare(r.from) >= 0 || a.pinned && v[0] == r.from[0]
	})
}

func (a Asked) unmet(has string) string {
	return fmt.Sprintf("the project asks for %s %s (%s), and the sandbox finds %s", programNames[a.Program], a.Wants, a.Where, has)
}
