package verify

// What a project's access lets a check reach is the sandbox's to hold. Here is what follows when
// it did not let a check through: the check is left to CI where somebody waits for CI, and a person
// is asked everywhere else. It is told from what the check wrote, so a package of go that did not
// fail on a refusal keeps its own word.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	busyNote = "a port it needs is busy"
	lateNote = "out of time, and " + refusedNote
	// leftNote is of a test whose red nobody will see: CI shows it green and no more.
	leftNote = "the sandbox refused it, left to CI"
	// packagesNamed bounds how many packages a line names.
	packagesNamed = 30
)

var (
	busy = regexp.MustCompile(`(?i)address already in use|\bEADDRINUSE\b`)

	// goEnded is the line go test ends a package with.
	goEnded = regexp.MustCompile(`^(ok  |FAIL|\?   )\t([\w./~+-]+)(.*)$`)
	// goBlock begins what a build says of one package.
	goBlock = regexp.MustCompile(`^# ([\w./~+-]+)`)
)

// Busy reports whether a line of output says that a port is taken.
func Busy(line []byte) bool { return busy.Match(line) }

// Left are the names of what was left to CI.
func (r Report) Left() (out []string) {
	for _, line := range r.Lines() {
		if name, ok := artifacts.LeftName(line); ok {
			out = append(out, name)
		}
	}
	return out
}

// passedAny says whether a check of a profile passed.
func (r Report) passedAny() bool {
	return slices.ContainsFunc(r.results, func(p *result) bool {
		return !p.hook && !p.unread && slices.ContainsFunc(p.lines, func(l line) bool { return l.state == "pass" })
	})
}

// accessNote says with what access the checks ran, nothing for a run begun before a project said.
func (r Request) accessNote() string {
	if r.Place == InContainer {
		return "The checks ran in the container " + quoted(r.Container) + ", which reaches what it mounts and the network."
	}
	var out string
	switch r.Access {
	case "":
		return ""
	case "open":
		out = "Access of the checks: open, the ports of this Mac but Reel's own."
	default:
		out = "Access of the checks: closed, no port of this Mac."
	}
	if r.AccessNote != "" {
		out += " " + r.AccessNote
	}
	return out
}

// portBusy says whether a command that did not pass met a port somebody else holds. Only an open
// one can hold a port at all.
func (c *checks) portBusy(done Done) bool {
	return c.req.Access == "open" && done.Busy && done.Code != 0
}

// left says whether what the sandbox refuses is left to CI.
func (c *checks) left() bool { return c.req.Place == "" && c.req.Access != "" && c.req.ToCI }

func (r *result) leftToCI(check, note string) {
	r.lines = append(r.lines, line{"left", r.profile + ": " + check + ": left to CI (" + note + ")", check})
}

// refuse is the line of a check that the sandbox refused.
func (c *checks) refuse(r *result, check, note string) {
	if c.left() {
		r.leftToCI(check, note)
		return
	}
	r.line(check, "blocked", note)
}

// met is what the output of a package, or of its build, showed.
type met struct{ refused, busy bool }

func (m *met) see(refused, busy bool) {
	m.refused = m.refused || refused
	m.busy = m.busy || busy
}

func (m met) with(o met) met { return met{m.refused || o.refused, m.busy || o.busy} }

type goFailed struct {
	name  string
	said  met
	built bool // false for one whose build or set-up failed with nothing said of it
}

// goRun reads what go test writes, package by package. It keeps the names of the packages and what
// was seen of each, and nothing of the text.
type goRun struct {
	failed []goFailed
	passed bool
	// now is what the package under way said, blocks what builds said, block the one under way.
	now    met
	blocks map[string]met
	block  string
}

func (g *goRun) see(line []byte, refused, busy bool) {
	text := strings.TrimRight(string(line), "\r\n")
	if m := goEnded.FindStringSubmatch(text); m != nil {
		g.block = ""
		if m[1] == "FAIL" {
			said, has := g.blocks[m[2]]
			unbuilt := strings.Contains(m[3], "[build failed]") || strings.Contains(m[3], "[setup failed]")
			g.failed = append(g.failed, goFailed{m[2], g.now.with(said), has || !unbuilt})
		}
		g.passed = g.passed || m[1] == "ok  "
		g.now = met{}
		return
	}
	if m := goBlock.FindStringSubmatch(text); m != nil {
		if g.blocks == nil {
			g.blocks = map[string]met{}
		}
		g.block = m[1]
		g.blocks[g.block] = g.blocks[g.block].with(met{})
		return
	}
	for _, mark := range []string{"=== ", "--- ", "FAIL", "PASS"} {
		if strings.HasPrefix(text, mark) {
			g.block = ""
		}
	}
	switch {
	case g.block != "":
		said := g.blocks[g.block]
		said.see(refused, busy)
		g.blocks[g.block] = said
	// What the go command says of itself is of no package.
	case !strings.HasPrefix(text, "go: "):
		g.now.see(refused, busy)
	}
}

// judge gives the check by package, and reports false when no package is named as failed: the
// check is then judged whole.
func (g *goRun) judge(c *checks, r *result, check, note string, done Done) bool {
	if len(g.failed) == 0 {
		return false
	}
	// A package that did not build and was told nothing of did not build for another one.
	var builds met
	for _, name := range slices.Sorted(maps.Keys(g.blocks)) {
		builds = builds.with(g.blocks[name])
	}
	var fail, held, refused []string
	for _, p := range g.failed {
		if !p.built {
			p.said = p.said.with(builds)
		}
		switch {
		case p.said.busy && c.req.Access == "open":
			held = append(held, p.name)
		case p.said.refused:
			refused = append(refused, p.name)
		default:
			fail = append(fail, p.name)
		}
	}
	r.output = append(r.output, done.Output...)
	if len(fail) > 0 {
		r.line(check, "fail", note)
	}
	if len(held) > 0 {
		r.line(check, "blocked", busyNote+": "+packages(held))
	}
	if len(refused) == 0 {
		return true
	}
	c.refuse(r, check, packages(refused)+": not judged here, and may hold real faults; the sandbox or the closed network refused them")
	if c.left() && g.passed && len(fail) == 0 && len(held) == 0 {
		r.line(check, "pass", note+", the other packages")
	}
	return true
}

func packages(names []string) string {
	slices.Sort(names)
	names = slices.Compact(names)
	if more := len(names) - packagesNamed; more > 0 {
		return fmt.Sprintf("packages %s and %d more", strings.Join(names[:packagesNamed], " "), more)
	}
	return "packages " + strings.Join(names, " ")
}
