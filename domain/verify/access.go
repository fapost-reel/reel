package verify

// What a project's access lets a check reach is the sandbox's to hold. Here is what follows when
// it did not let a check through: the check is left to CI where somebody waits for CI, and a person
// is asked everywhere else. It is told from what the check wrote, so a package of go that did not
// fail on a refusal keeps its own word.

import (
	"context"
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
	r.lines = append(r.lines, line{state: "left", text: r.profile + ": " + check + ": left to CI (" + note + ")", check: check,
		note: note, took: r.clock.take()})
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
	tests testsOf
	// over says that not every line of its tests was kept, stray that it said something outside its failed
	// tests, unstarted that it panicked for a refusal before any test ran.
	over, stray, unstarted bool
}

// ordinary says that the package failed in its tests and in nothing else that is seen, and each of them
// told why.
func (p goFailed) ordinary() bool {
	return p.built && !p.over && !p.tests.hidden && p.tests.ending && p.tests.told()
}

// onlyRefused says that nothing of a refused package can be seen to have failed for a reason of its own: no
// test of it ran, or it ended in the ordinary way, said nothing outside its failed tests, and each message of
// these shows the refusal. Any other end, as a panic of a test, a limit, an exit, a race or a build, may hide a fault.
func (p goFailed) onlyRefused() bool {
	if p.unstarted {
		return true
	}
	if !p.built || p.over || p.stray || p.tests.hidden || !p.tests.ending {
		return false
	}
	for name, lines := range p.tests.failed {
		if len(lines) == 0 && !p.tests.within(name) || !eachRefused(lines) {
			return false
		}
	}
	return len(p.tests.failed) > 0
}

// messageLine begins a message of a test.
var messageLine = regexp.MustCompile(`^\s*\S+\.go:\d+: `)

// eachRefused says whether each message of a failed test shows a refusal in one of its lines. A message goes
// on over the lines further in, and what a test wrote without its place is a message of its own.
func eachRefused(lines []string) bool {
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	shown := true
	for _, l := range lines {
		if messageLine.MatchString(l) || indent(l) <= indent(lines[0]) {
			if !shown {
				return false
			}
			shown = false
		}
		shown = shown || Refusal([]byte(l))
	}
	return shown
}

var (
	// traceLine is a line of what go writes after a panic of the first goroutine, initFrame the one of a function
	// that runs before any test.
	traceLine = regexp.MustCompile(`^(goroutine 1 \[running\]:|\t\S.*|[^\s()]+\S*\(.*\)|created by \S.*)$`)
	initFrame = regexp.MustCompile(`^[^\s()]+\.init(\.\d+)?\(\)$`)
)

// trace is a panic for a refusal that is all a package said.
type trace struct{ begun, broken, init bool }

func (t *trace) hear(text string, refused bool) {
	if !t.begun {
		t.begun, t.broken = true, !refused || !strings.HasPrefix(text, "panic: ")
		return
	}
	t.broken = t.broken || !traceLine.MatchString(text)
	t.init = t.init || initFrame.MatchString(text)
}

func (t trace) unstarted() bool { return t.begun && !t.broken && t.init }

// goRun reads what go test writes, package by package. It keeps the names of the packages, what was seen
// of each, and of the text the lines of the failed tests alone.
type goRun struct {
	failed []goFailed
	passed bool
	// tests are the failed tests of the package under way, read what is kept of their lines, over that
	// there was more of them than is kept.
	tests testsOf
	read  int
	over  bool
	// stray says that the package said something outside its failed tests.
	stray bool
	trace trace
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
			g.failed = append(g.failed, goFailed{name: m[2], said: g.now.with(said), built: has || !unbuilt, tests: g.tests, over: g.over, stray: g.stray, unstarted: g.trace.unstarted()})
		}
		g.passed = g.passed || m[1] == "ok  "
		g.now, g.tests, g.stray, g.trace = met{}, testsOf{}, false, trace{}
		return
	}
	// What the go command says of itself is of no package.
	own := !strings.HasPrefix(text, "go: ") && strings.TrimSpace(text) != ""
	if own {
		g.trace.hear(text, refused)
	}
	g.tests.hear(text, func(line string) bool {
		g.read += len(line)
		g.over = g.over || g.read > testsRead
		return !g.over
	})
	g.stray = g.stray || own && len(g.tests.open) == 0 && text != "FAIL" && text != "PASS"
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
// check is then judged whole. cmd is what wrote the output.
func (g *goRun) judge(ctx context.Context, c *checks, r *result, cmd Command, check, note string, done Done) (bool, error) {
	if len(g.failed) == 0 {
		return false, nil
	}
	// A package that did not build and was told nothing of did not build for another one.
	var builds met
	for _, name := range slices.Sorted(maps.Keys(g.blocks)) {
		builds = builds.with(g.blocks[name])
	}
	var held, refused, unrun []string
	var failed []goFailed
	for _, p := range g.failed {
		if !p.built {
			p.said = p.said.with(builds)
		}
		switch {
		case p.said.busy && c.req.Access == "open":
			held = append(held, p.name)
		case p.said.refused:
			refused = append(refused, p.name)
			if p.onlyRefused() {
				unrun = append(unrun, p.name)
			}
		default:
			failed = append(failed, p)
		}
	}
	fail, old, err := c.oldPackages(ctx, cmd, failed)
	if err != nil {
		return true, err
	}
	r.output = append(r.output, done.Output...)
	// One run of go, and the one without the change, may give several lines.
	defer r.share(len(r.lines))
	if len(fail) > 0 {
		r.line(check, "fail", note)
	}
	if old != "" {
		r.line(check, "fail", "")
		r.old(len(r.lines)-1, old)
	}
	if len(held) > 0 {
		r.line(check, "blocked", busyNote+": "+packages(held))
	}
	if len(refused) == 0 {
		return true, nil
	}
	// Before the line names them: it sorts them in place and has room for only so many.
	if c.left() {
		c.macOnly(refused)
	}
	c.refuse(r, check, packages(refused)+": not judged here, and may hold real faults; the sandbox or the closed network refused them")
	if c.left() && len(unrun) > 0 {
		r.lines[len(r.lines)-1].unrun = r.profile + ": " + check + ", " + packages(unrun)
	}
	if c.left() && g.passed && len(fail) == 0 && len(held) == 0 {
		r.line(check, "pass", note+", the other packages")
	}
	return true, nil
}

func packages(names []string) string {
	slices.Sort(names)
	names = slices.Compact(names)
	if more := len(names) - packagesNamed; more > 0 {
		return fmt.Sprintf("packages %s and %d more", strings.Join(names[:packagesNamed], " "), more)
	}
	return "packages " + strings.Join(names, " ")
}
