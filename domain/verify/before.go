package verify

// A package of go whose tests failed is tested again in a copy of the tree with every changed file put back
// to the base. Red there too, for the same reason, is nothing the change can mend: its line says blocked, and
// a person is asked. Whatever is in doubt keeps it failed, and so does every other check: two runs of one
// that say the same prove nothing, since it may read the list of changed files or print its verdict alone.

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	// testsRead bounds what is kept of the lines of failed tests; past it nothing is said to be old.
	testsRead = 256 << 10
	// testsNamed bounds how many old tests a line names.
	testsNamed = 3
)

// goFailedTest is the line go test heads a failed test with, further in for a subtest.
var goFailedTest = regexp.MustCompile(`^( *)--- FAIL: (\S+) \(`)

// compares says whether a red check is run again without the change. A hotfix is there to mend a red of
// the base. A change of a profile or a map cannot be told by it: the command of the copy is made from the
// change's own table, so a command the change broke is red in both. A container has the tree and no copy
// beside it: what ran there again would be the change once more. With the ports open a test may leave
// something in a service, which the second run would find.
func (c *checks) compares() bool {
	return c.req.Compares && c.req.Place == "" && c.req.Access == "closed" && !c.explain && c.req.Before != "" && (c.req.Evidence == nil || !c.req.Evidence.Hotfix) &&
		!slices.ContainsFunc(c.req.Changed, func(name string) bool {
			return strings.HasPrefix(name, ".ai/profiles/") || strings.HasPrefix(name, ".ai/verify/")
		})
}

// level is a line of a test with the root of its tree taken out, the one thing two runs of one red differ
// in. A time or a number is a part of what the test said.
func (c *checks) level(text string) string {
	text = strings.TrimRight(text, " \t\r")
	return strings.ReplaceAll(strings.ReplaceAll(text, c.req.Before, "<tree>"), c.req.Root, "<tree>")
}

// old turns a failed line into one that was red without the change too.
func (r *result) old(at int, why string) {
	l := r.lines[at]
	head, _, _ := strings.Cut(l.text, ": fail")
	l.state, l.note, l.old = "blocked", artifacts.OldWords+": "+why, true
	l.text = head + ": blocked (" + l.note + ")"
	r.lines[at] = l
}

// testsOf keeps what a failed package said of its failed tests.
type testsOf struct {
	// failed are the lines each failed test wrote itself, by its name.
	failed map[string][]string
	// ending is that the last line was go's bare FAIL, which a package that ended in the ordinary way
	// writes right before its own line; a panic, an exit and a limit write none there.
	ending bool
	// hidden is that a failed test was headed in the middle of a line, after what was printed with no end of
	// its own: nobody knows then what the package said of it.
	hidden bool
	// open are the failed tests whose lines are being read, the outermost first.
	open []openTest
}

type openTest struct {
	indent int
	name   string
}

// hear reads a line of the package under way.
func (t *testsOf) hear(text string, keep func(string) bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	t.ending = text == "FAIL"
	indent := len(text) - len(strings.TrimLeft(text, " "))
	for len(t.open) > 0 && t.open[len(t.open)-1].indent >= indent {
		t.open = t.open[:len(t.open)-1]
	}
	// Further in, only a subtest of the test under way is a test: a test may print what go wrote of another.
	if m := goFailedTest.FindStringSubmatch(text); m != nil &&
		(indent == 0 || len(t.open) > 0 && strings.HasPrefix(m[2], t.open[len(t.open)-1].name+"/")) {
		if t.failed == nil {
			t.failed = map[string][]string{}
		}
		if _, ok := t.failed[m[2]]; !ok && keep(m[2]) {
			t.failed[m[2]] = nil
		}
		t.open = append(t.open, openTest{indent, m[2]})
		return
	}
	t.hidden = t.hidden || strings.Contains(text, "--- FAIL: ")
	if len(t.open) > 0 {
		if name := t.open[len(t.open)-1].name; keep(text) {
			t.failed[name] = append(t.failed[name], text)
		}
	}
}

// told says whether every failed test wrote why, itself or by a subtest.
func (t testsOf) told() bool {
	for name, lines := range t.failed {
		if len(lines) == 0 && !t.within(name) {
			return false
		}
	}
	return len(t.failed) > 0
}

// within says whether a subtest of a failed test failed.
func (t testsOf) within(name string) bool {
	return slices.ContainsFunc(slices.Collect(maps.Keys(t.failed)), func(n string) bool { return strings.HasPrefix(n, name+"/") })
}

// editedTests says whether the change touches a test of the package, or the data of one. A package of the
// root folder cannot be told from its name, so any test there counts for every package.
func (c *checks) editedTests(pkg string) bool {
	return slices.ContainsFunc(c.req.Changed, func(name string) bool {
		if !strings.HasSuffix(name, "_test.go") && !strings.Contains("/"+name, "/testdata/") {
			return false
		}
		dir := packageDir(name)
		return dir == "." || pkg == dir || strings.HasSuffix(pkg, "/"+dir)
	})
}

// oldPackages takes from the failed packages those whose every failed test fails without the change with
// the same lines, and says what of them. cmd is what they failed in.
func (c *checks) oldPackages(ctx context.Context, cmd Command, failed []goFailed) (rest []string, why string, err error) {
	var asked []goFailed
	for _, p := range failed {
		if c.compares() && p.ordinary() && !c.editedTests(p.name) {
			asked = append(asked, p)
		} else {
			rest = append(rest, p.name)
		}
	}
	names := func(list []goFailed) (out []string) {
		for _, p := range list {
			out = append(out, p.name)
		}
		return out
	}
	if len(asked) == 0 {
		return rest, "", nil
	}
	slices.SortFunc(asked, func(a, b goFailed) int { return strings.Compare(a.name, b.name) })
	base := &goRun{}
	// The very command, passed packages among it: a test alone may fail for want of what ran ahead of it. Never
	// nil, which would be the tree itself.
	cmd.See, cmd.Without, cmd.Untouched = base.see, append([]string{}, c.req.Changed...), true
	done, err := c.run.Run(ctx, cmd)
	// Out of time it does not set c.late: the check has its verdict already.
	if err != nil || done.Late || done.Over || done.Uncopied != "" || done.Code <= 0 || done.Code >= 126 || c.portBusy(done) {
		return append(rest, names(asked)...), "", err
	}
	var old []string
	for _, p := range asked {
		i := slices.IndexFunc(base.failed, func(b goFailed) bool { return b.name == p.name })
		if i < 0 || !base.failed[i].ordinary() || base.failed[i].said.refused || !c.sameTests(p.tests, base.failed[i].tests) {
			rest = append(rest, p.name)
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(p.tests.failed)) {
			if lines := p.tests.failed[name]; len(lines) > 0 {
				old = append(old, p.name+" "+name+": "+strings.TrimSpace(c.level(lines[0])))
			}
		}
	}
	if len(old) == 0 {
		return rest, "", nil
	}
	why = strings.Join(old[:min(len(old), testsNamed)], "; ")
	if more := len(old) - testsNamed; more > 0 {
		why += " and " + strconv.Itoa(more) + " more"
	}
	return rest, clip(why), nil
}

// sameTests says whether each failed test failed without the change too, with the same lines.
func (c *checks) sameTests(with, without testsOf) bool {
	for name, lines := range with.failed {
		was, ok := without.failed[name]
		if !ok || !slices.EqualFunc(lines, was, func(a, b string) bool { return c.level(a) == c.level(b) }) {
			return false
		}
	}
	return true
}
