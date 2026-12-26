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
	ProgramFiles = []string{"package.json", ".nvmrc", ".node-version"}
	// ProgramLocks are those whose names alone say something.
	ProgramLocks = nodeLocks
)

// wantsLimit is how many characters of a project's condition a person is shown.
const wantsLimit = 60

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
	// doubt says that a file of the project names a version that is not understood.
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
func Programs(profiles []string, tree Tree) ([]Asked, error) {
	c := &checks{req: Request{Profiles: profiles}, files: tree.Files(), tree: tree}
	doubt, texts := false, map[string]string{}
	for _, name := range ProgramFiles {
		// A link leads who knows where.
		link, there := c.files[name]
		doubt = doubt || link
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
	add := func(where, wants string, pinned bool) {
		wants = strings.Join(strings.Fields(wants), " ")
		read := conditions
		if pinned {
			read = pin
		}
		ranges := read(wants)
		doubt = doubt || wants != "" && len(ranges) == 0
		if len(ranges) > 0 {
			if all := []rune(wants); len(all) > wantsLimit {
				wants = string(all[:wantsLimit]) + "…"
			}
			out = append(out, Asked{Program: "node", Where: where, Wants: wants, ranges: ranges, pinned: pinned})
		}
	}
	var manifest struct{ Engines json.RawMessage }
	var engines struct{ Node string }
	if text := texts["package.json"]; text != "" {
		err := json.Unmarshal([]byte(text), &manifest)
		if err == nil && manifest.Engines != nil {
			err = json.Unmarshal(manifest.Engines, &engines)
		}
		// What stands there in another shape may name a version too.
		doubt = doubt || err != nil
		add("engines.node in package.json", engines.Node, false)
	}
	for _, name := range []string{".nvmrc", ".node-version"} {
		add(name, firstWords(texts[name]), true)
	}
	if len(out) == 0 {
		return nil, nil
	}
	needed, err := c.startsNode(texts["package.json"])
	if err != nil {
		return nil, err
	}
	npm := c.manager(texts["package.json"]) == "npm"
	for i := range out {
		out[i].Needed, out[i].doubt, out[i].npm = needed, doubt, npm
	}
	return out, nil
}

// startsNode says that a check of the profile node starts Node for certain: one of its scripts is there,
// no layer drops it and no other profile covers it. Bun runs scripts without a Node, and a script or a
// command of the project's own may start anything.
func (c *checks) startsNode(manifest string) (bool, error) {
	stack, broken, err := c.stacked()
	if err != nil || stack == nil || len(broken) > 0 || !slices.Contains(stack.order, "node") || c.manager(manifest) == "bun" {
		return false, err
	}
	c.stack = stack
	p := stack.of["node"]
	if !p.there || p.linked || p.script {
		return false, nil
	}
	rows, bad := c.table("node", p)
	if bad != "" {
		return false, nil
	}
	for role, script := range map[string]string{"tests": "test", "lint": "lint", "typecheck": "typecheck"} {
		others := slices.ContainsFunc(rows, func(r row) bool { return r.role == role && (r.field == "drop" || r.field == "command") }) ||
			slices.ContainsFunc(stack.order, func(name string) bool { return stack.mayCover(name, role) })
		if !others && declares(manifest, script) {
			return true, nil
		}
	}
	return false, nil
}

// mayCover says that a line of the profile's covers: leads to the check of the profile node, itself or
// through a layer. Whether it holds depends on the change and on files that are not read here.
func (s *stack) mayCover(by, role string) bool {
	return slices.ContainsFunc(s.of[by].list("covers"), func(item string) bool {
		named, covered, _ := strings.Cut(item, ":")
		return covered == role && (named == "node" || s.owner(role, s.chain(named)) == "node")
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
	saidVersion  = regexp.MustCompile(`\bv?(\d{1,9})\.(\d{1,9})\.(\d{1,9})`)
	// condition is one comparator of npm's ranges.
	condition = regexp.MustCompile(`^(>=|<=|>|<|=|\^|~>|~)?v?(\d{1,9}|[xX*])(?:\.(\d{1,9}|[xX*]))?(?:\.(\d{1,9}|[xX*]))?$`)
	afterSign = regexp.MustCompile(`([<>=^~]) +`)
	hyphen    = regexp.MustCompile(`^(\S+) - (\S+)$`)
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

// conditions reads a range of npm, one element for each side of "||", nil when any of it is not understood.
func conditions(text string) []versions {
	if text == "" {
		return nil
	}
	var out []versions
	for side := range strings.SplitSeq(text, "||") {
		side = strings.TrimSpace(side)
		parts := strings.Fields(afterSign.ReplaceAllString(side, "$1"))
		if m := hyphen.FindStringSubmatch(side); m != nil {
			parts = []string{">=" + m[1], "<=" + m[2]}
		}
		all := versions{version{}, endless}
		for _, part := range parts {
			one, ok := comparator(part)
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

func comparator(text string) (versions, bool) {
	m := condition.FindStringSubmatch(text)
	if m == nil {
		return versions{}, false
	}
	v, given := numbers(m[2:])
	if given == 0 {
		return versions{version{}, endless}, true
	}
	switch m[1] {
	case ">=":
		return versions{v, endless}, true
	case ">":
		return versions{v.next(given), endless}, true
	case "<":
		return versions{version{}, v}, true
	case "<=":
		return versions{version{}, v.next(given)}, true
	case "~", "~>":
		return versions{v, v.next(min(given, 2))}, true
	case "^":
		// The first number that is not zero stays, or the last one given.
		first := 1 + slices.IndexFunc(v[:], func(n int) bool { return n > 0 })
		if first == 0 {
			first = given
		}
		return versions{v, v.next(min(first, given))}, true
	}
	return versions{v, v.next(given)}, true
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

// Unmet says which version the project asks for and the sandbox does not find, "" when all is well or
// what the program said is no version. held says that no run can pass as it is: a check needs the program,
// and there is none or it is older than anything the project asks for. said is what the program answered.
// narrowed says that the checks run only what a change reaches, which may be nothing that starts the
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
	return fmt.Sprintf("the project asks for Node %s (%s), and the sandbox finds %s", a.Wants, a.Where, has)
}
