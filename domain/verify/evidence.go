package verify

// Evidence of the tests, once the project's checks have passed: each test of the table of what can
// break is run by itself twice in a copy of the tree, with the whole change, where it has to pass,
// and with the code of the change put back to the base, where it has to fail. The code is the only
// difference between the two. The program is the witness, not the agent. A hotfix is asked for one
// test of the bug that passes in the tree.

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	riskProfile = "risk test"
	bugProfile  = "bug test"
	// copyTimeout bounds a Go test in a copy. Both runs have it: a slow test would else pass with
	// the change and be "red" without it.
	copyTimeout = "3m"
	noteLimit   = 300

	outOfTimeNote = "the time of the checks ran out before it was proved"
	// giver says who brings what is missing: a repair goes back to that stage.
	giver = "; the stage that writes the change gives this"
)

// The lines of a run of one test that are read, wherever they stand in its output.
var (
	goLines = regexp.MustCompile(`=== RUN|--- (PASS|FAIL|SKIP):|\[build failed\]|\[setup failed\]|\[no tests to run\]|\.go:\d+:\d+:|no non-test Go files|test timed out after|signal: killed`)
	// scriptLines are the verdicts of a project's script, and the word of a test process killed.
	scriptLines = regexp.MustCompile(`^[^:\s][^:]*: (?:[^:]|:\S)+: (pass|fail|skip|incomplete)\b|^signal: killed|\bKilled: 9\b`)
	// killedInShell is a shell saying it of a command of a script.
	killedInShell = regexp.MustCompile(`\bKilled: 9\b`)
	// killed is go saying that something from outside ended a program of its own, such as a test
	// for want of memory.
	killed = regexp.MustCompile(`(?m)^(?:(?:\S+: )?\S*(?:compile|link|vet|asm|cgo): )?signal: killed\s*$`)

	testFunc   = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Example)\w*)\(`)
	ranTest    = regexp.MustCompile(`=== RUN\s+([^\s/]+)`)
	endedTest  = regexp.MustCompile(`--- (PASS|FAIL|SKIP): ([^\s/]+) \(`)
	unmade     = regexp.MustCompile(`(?m)^FAIL\s.*\[(build|setup) failed\]`)
	failedAt   = regexp.MustCompile(`(?m)^\s*(\S+_test\.go:\d+: .*)$`)
	compiledAt = regexp.MustCompile(`(?m)^.*\.go:\d+:\d+:.*$`)
)

// kind is how one run of a test ended.
type kind int

const (
	endPassed kind = iota
	// endFailed is the test itself not passing, or not building: without the change that is its red.
	endFailed
	// endSilent is a run in which nothing of the test ran, or that failed beside it.
	endSilent
	// endUnrun is a script that skipped the test: nobody ran it.
	endUnrun
	endHeld
	endUnfinished
)

type ending struct {
	kind kind
	note string
	// elsewhere says that the test does not build or cannot be set up, and no error names its own
	// file.
	elsewhere bool
	output    []byte
}

// way runs one test by one profile: in the tree for nil, else in a copy of it with the paths of
// without put back. red says that this is the run without the change.
type way func(ctx context.Context, without []string, red bool) (ending, error)

// proofs is the evidence being gathered.
type proofs struct {
	*checks
	// spent says that the time of the checks ran out: no further test is run.
	spent bool
}

// evidence adds what the tests of the request show to a report whose checks passed.
func (c *checks) evidence(ctx context.Context, report *Report) error {
	asked, p := c.req.Evidence, &proofs{checks: c}
	r := &result{profile: riskProfile}
	if asked.Hotfix {
		r.profile = bugProfile
	}
	r.clock = p.clock.fresh()
	defer func() { r.clock = nil }()
	var tests, others []string
	for _, name := range asked.Tests {
		// Only a file of the tree is run: a path of a document matches nothing else.
		if link, ok := c.files[name]; ok && !link && (asked.Hotfix || slices.Contains(c.req.Changed, name)) {
			tests = append(tests, name)
		} else {
			others = append(others, quoted(name))
		}
	}
	var err error
	switch {
	case asked.Hotfix && len(tests) == 0:
		r.line("What can break", "fail", "name the test that reproduces the bug, by its path in backticks, in a table headed What can break"+giver)
	// Before any copy is made: the container has the tree and nothing beside it.
	case c.req.Place != "":
		for _, test := range tests {
			r.skip(quoted(test), "not proved: "+containedNote)
		}
	case asked.Hotfix:
		err = p.bug(ctx, r, tests)
	default:
		if len(others) > 0 {
			report.notes = append(report.notes, "Named under What can break and no file of this change: "+strings.Join(others, ", "))
		}
		err = p.risks(ctx, r, tests, asked.Skips)
	}
	if len(r.lines) > 0 {
		report.results = append(report.results, r)
	}
	return err
}

// risks proves each risk test: green with the change, then red without it.
func (p *proofs) risks(ctx context.Context, r *result, tests []string, skips []artifacts.Skip) error {
	for _, test := range tests {
		if why := badName(test); why != "" {
			r.line(quoted(test), "fail", why+giver)
			continue
		}
		if i := slices.IndexFunc(skips, func(s artifacts.Skip) bool { return s.Path == test }); i >= 0 {
			r.skip(test, "not seen red first: "+clip(skips[i].Reason))
			continue
		}
		green, red, err := p.proof(ctx, test, false)
		if err != nil {
			return err
		}
		// What the others could not prove, a profile whose tests are covered may: its answer is taken when
		// it proves, when the test fails there on the change, or when nobody else ran the test or met the
		// refusal it did. What the others were refused is otherwise left to CI, and their failure stands.
		if green.kind == endUnrun || green.kind == endPassed && slices.Contains([]kind{endSilent, endUnrun, endPassed}, red.kind) {
			other, without, err := p.proof(ctx, test, true)
			if err != nil {
				return err
			}
			if other.kind == endPassed && without.kind == endFailed || other.kind == endFailed ||
				!wasLeft(green) && !wasLeft(red) && (green.kind == endUnrun && other.kind != endUnrun ||
					(green.kind == endUnrun || red.kind == endUnrun) && (wasLeft(other) || wasLeft(without))) {
				green, red = other, without
			}
		}
		if green.kind != endPassed {
			p.report(r, test, green)
			continue
		}
		switch red.kind {
		case endFailed:
			r.line(test, "pass", "red without the change: "+clip(red.note)+"; green with it")
		case endHeld:
			r.line(test, "blocked", clip(red.note))
		case endUnfinished:
			r.line(test, "incomplete", clip(red.note))
		case endUnrun:
			r.skip(test, "not proved: "+clip(red.note))
		default:
			r.line(test, "fail", "never seen red: "+clip(red.note)+"; make it fail without the code it tests, or say under"+
				" ## Tests not seen red first of the change report why it cannot"+giver)
		}
	}
	return nil
}

// proof runs a test on the change and, when it passes, without it.
func (p *proofs) proof(ctx context.Context, test string, covered bool) (green, red ending, err error) {
	// In a copy too: what depends on the place of the tree is no red of the change.
	green, ways, err := p.green(ctx, test, []string{}, covered)
	if err == nil && green.kind == endPassed {
		refused := green.note == leftNote
		red, err = p.red(ctx, test, ways)
		// What one profile was refused is not lost where another passed the test and then skips it.
		if refused && red.kind == endUnrun && !wasLeft(red) {
			red.note = leftNote + "; " + red.note
		}
	}
	return green, red, err
}

// report says why a test was not seen passing by itself.
func (p *proofs) report(r *result, test string, e ending) {
	switch e.kind {
	case endUnrun:
		r.skip(test, "not proved: "+clip(e.note))
	case endHeld:
		r.line(test, "blocked", clip(e.note))
	case endUnfinished:
		r.line(test, "incomplete", clip(e.note))
	default:
		where := ""
		if r.profile == riskProfile {
			where = ", in a copy of the tree; mend that, or say under ## Tests not seen red first of the change report why it cannot"
		}
		r.line(test, "fail", "it does not pass run by itself: "+clip(e.note)+where+giver)
		r.output = append(r.output, e.output...)
	}
}

// bug asks a hotfix for one test of the bug that passes by itself.
func (p *proofs) bug(ctx context.Context, r *result, tests []string) error {
	ends := make([]ending, len(tests))
	seen := false
	// The lines come after all the tests ran, so each test's time is taken as it ends.
	spent := make([]took, len(tests))
	for i, test := range tests {
		if badName(test) != "" {
			continue
		}
		var err error
		if ends[i], _, err = p.green(ctx, test, nil, false); err != nil {
			return err
		}
		if ends[i].kind == endUnrun {
			other, _, err := p.green(ctx, test, nil, true)
			if err != nil {
				return err
			}
			// What was refused is left to CI unless the test passed or failed here.
			if other.kind == endPassed || other.kind == endFailed ||
				!wasLeft(ends[i]) && (other.kind != endUnrun || wasLeft(other)) {
				ends[i] = other
			}
		}
		seen = seen || ends[i].kind == endPassed
		spent[i] = r.clock.take()
	}
	for i, test := range tests {
		why := badName(test)
		switch {
		case why != "":
			r.line(quoted(test), "fail", why+giver)
		case ends[i].kind == endPassed:
			r.line(test, "pass", "seen passing by itself")
		case seen:
			r.skip(test, "not seen passing by itself")
		default:
			p.report(r, test, ends[i])
		}
		if spent[i].how != "" {
			r.lines[len(r.lines)-1].took = spent[i]
		}
	}
	return nil
}

// green runs a test on the change by every profile that can: one that fails it wins over one that
// passes it. ways are those of the profiles that passed it.
func (p *proofs) green(ctx context.Context, test string, copied []string, covered bool) (out ending, ways []way, err error) {
	all, whys, err := p.ways(test, covered)
	if err != nil {
		return out, nil, err
	}
	var bad, stuck []ending
	refused := false
	for _, run := range all {
		e, err := run(ctx, copied, false)
		if err != nil {
			return out, nil, err
		}
		switch e.kind {
		case endPassed:
			ways = append(ways, run)
		case endFailed, endSilent:
			bad = append(bad, e)
		case endUnrun:
			refused = refused || wasLeft(e)
			whys = first(whys, e.note)
		default:
			stuck = append(stuck, e)
		}
	}
	switch {
	case len(bad) > 0:
		return bad[0], nil, nil
	case len(ways) > 0 && refused:
		return ending{kind: endPassed, note: leftNote}, ways, nil
	case len(ways) > 0:
		return ending{kind: endPassed}, ways, nil
	case len(stuck) > 0:
		return worst(stuck), nil, nil
	case len(whys) == 0:
		whys = []string{"no profile of the project can run it"}
	}
	return ending{kind: endUnrun, note: strings.Join(whys, "; ")}, nil, nil
}

// worst is what a person mends before what is run again.
func worst(ends []ending) ending {
	if i := slices.IndexFunc(ends, func(e ending) bool { return e.kind == endHeld }); i >= 0 {
		return ends[i]
	}
	return ends[0]
}

// red runs a test without the change: one red is the proof.
func (p *proofs) red(ctx context.Context, test string, ways []way) (ending, error) {
	without, others := []string{}, []string{}
	for _, name := range p.req.Changed {
		switch {
		case !stays(test, name, p.req.Proves):
			without = append(without, name)
		case name != test && helps(name):
			others = append(others, name)
		}
	}
	var rest, stuck, unrun []ending
	for _, run := range ways {
		e, err := run(ctx, without, true)
		// Another kept file, a test beside it or a package of fakes, may be what does not build
		// without the change: only the run with those put back too says anything of this test.
		if err == nil && e.elsewhere && len(others) > 0 {
			e, err = run(ctx, slices.Concat(without, others), true)
		}
		switch {
		case err != nil || e.kind == endFailed:
			return e, err
		case e.kind == endHeld || e.kind == endUnfinished:
			stuck = append(stuck, e)
		case e.kind == endUnrun:
			unrun = append(unrun, e)
		default:
			rest = append(rest, e)
		}
	}
	switch {
	case len(stuck) > 0:
		return worst(stuck), nil
	case len(rest) > 0:
		return rest[0], nil
	}
	if i := slices.IndexFunc(unrun, wasLeft); i >= 0 {
		return unrun[i], nil
	}
	return unrun[0], nil
}

// wasLeft says that the sandbox refused the run and it is left to CI, whatever else is said of it.
func wasLeft(e ending) bool { return e.kind == endUnrun && strings.HasPrefix(e.note, leftNote) }

// otherSetUp are the manifests, locks and set-up files of node and php.
var otherSetUp = slices.Concat(nodeLocks, composerFiles, []string{"package.json", "npm-shrinkwrap.json", "tsconfig*.json",
	"jsconfig.json", "jest.*", "vitest.*", "vite.config.*", "babel.config.*", ".babelrc*", ".swcrc", ".npmrc", ".yarnrc.yml",
	"phpunit.xml*", "phpunit.dist.xml", ".env.testing"})

// stays says whether a changed path is left as in the change in the copy a test fails in: it is no
// code of the product but what the test is run by and helped by. proves is the mark of the stage,
// without which only what Reel kept before stays.
func stays(test, name string, proves bool) bool {
	if name == test || strings.HasPrefix(name, ".ai/") || slices.Contains(wholeModule, path.Base(name)) {
		return true
	}
	// Without its manifest or its set-up a runner of another stack cannot run at all.
	other := proves && !strings.HasSuffix(test, "_test.go")
	if other && matches(path.Base(name), otherSetUp...) {
		return true
	}
	isGo := strings.HasSuffix(name, ".go")
	for dir := range strings.SplitSeq(path.Dir(name), "/") {
		switch dir {
		// A new dependency is not to pass for a red.
		case "vendor", "testdata", "fixtures", "__tests__", "test", "tests", "testutil":
			return true
		case "spec":
			if !isGo {
				return true
			}
		case "__mocks__", "__fixtures__", "__snapshots__":
			if other {
				return true
			}
		}
	}
	// Packages of fakes and helpers, such as nodestest, and the other tests of its package.
	return isGo && (strings.HasSuffix(path.Base(path.Dir(name)), "test") ||
		strings.HasSuffix(name, "_test.go") && path.Dir(name) == path.Dir(test))
}

// helps reports whether a file that stays in the copy is Go code of the project's own that may call
// what was put back: it is put back too when a build fails elsewhere than in the test.
func helps(name string) bool {
	if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, ".ai/") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(path.Dir(name), "/"), func(dir string) bool { return dir == "vendor" || dir == "testdata" })
}

// badName is why a file of such a name is never run.
func badName(name string) string {
	switch {
	case strings.ContainsFunc(name, unicode.IsControl):
		return "its name has a control character, so it is not run"
	case strings.HasPrefix(name, "-") || strings.HasPrefix(path.Base(name), "-"):
		return "its name begins with '-', so it is not run"
	case strings.Contains(path.Dir(name), "..."):
		return "its folder has '...' in the name, so it is not run"
	}
	return ""
}

// quoted keeps a name on its line.
func quoted(name string) string {
	if strings.ContainsFunc(name, unicode.IsControl) {
		return strconv.Quote(name)
	}
	return name
}

// clip is a text as a note holds it: one short line.
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(s), " "))
	if len(s) <= noteLimit {
		return s
	}
	end := noteLimit
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "…"
}

// ways are the profiles that can run one test, and why the others cannot: those whose tests another
// covers, or the others.
func (p *proofs) ways(test string, covered bool) (ways []way, whys []string, err error) {
	names := p.req.Profiles
	if p.stack != nil {
		names = p.stack.order
	}
	for _, name := range names {
		if (p.coveredBy(name, "tests") != "") != covered {
			continue
		}
		script := ".ai/profiles/" + name + "/verify.sh"
		of, err := p.installed(name)
		if err != nil {
			return nil, nil, err
		}
		has := of.script
		var run way
		why := ""
		switch {
		case name == "generic" && !has:
		case p.stack != nil && p.stack.pure(name):
		case of.linked || p.stack == nil && of.get("extends") != "" || !has && name != "go" && (p.stack == nil || modules[name] == nil):
			why = "Reel does not run the profile " + name + " yet"
		case !has && name != "go" && !(p.req.Proves && witnessed[name] != nil):
			why = "Reel cannot run one test of the profile " + name + " by itself yet"
		case has && !slices.Contains(of.list("scope"), "changed"):
			why = "the profile " + name + " has no scope: changed, so it does not run one test"
		default:
			rows, bad := p.table(name, of)
			switch {
			case bad != "":
				why = "profile.yaml:" + bad
			case has:
				run, why, err = p.scriptWay(of.profile, rows, script, name, test)
			case name != "go":
				run, why, err = witnessed[name](p, name, rows, test)
			default:
				run, why, err = p.goWay(rows, test)
			}
		}
		if err != nil {
			return nil, nil, err
		}
		if run != nil {
			ways = append(ways, run)
		}
		if why != "" {
			whys = append(whys, why)
		}
	}
	return ways, whys, nil
}

// decided is the word of the maps on one file, read only when the full set is left to CI.
func (p *proofs) decided(profile, test string) (text string, mapped []decision, why string, err error) {
	owners := []string{profile}
	// A run begun before Reel read covers asks the profile's own map alone.
	if p.req.Main != nil && p.stack != nil {
		owners = p.mapOwners(profile)
	}
	var texts []string
	for _, owner := range owners {
		name := ".ai/verify/" + owner + ".map"
		if _, ok := p.files[name]; !ok || p.req.FullRun != "ci" {
			continue
		}
		of, err := p.read(name)
		if err != nil {
			return "", nil, "", err
		}
		texts = append(texts, of)
	}
	if texts == nil {
		return "", nil, "", nil
	}
	text = strings.Join(texts, "\n")
	mapped = decide(text, []string{test})
	if len(mapped) == 1 && mapped[0].words == "-" {
		why = "the map leaves it to CI"
	}
	return text, mapped, why, nil
}

// run starts a command of one test and reads how it ended, unless the time is spent.
func (p *proofs) start(ctx context.Context, cmd Command, read func(Done) ending) (ending, error) {
	if !p.spent {
		done, err := p.checks.run.Run(ctx, cmd)
		if err != nil {
			return ending{}, err
		}
		if p.spent = done.Late; !p.spent {
			if cmd.Report {
				return p.shut(done, reported(done, path.Base(cmd.Args[0]), read)), nil
			}
			return p.shut(done, stopped(done, read)), nil
		}
	}
	// The project's checks passed, so this is no failed check: a person decides.
	return ending{kind: endHeld, note: outOfTimeNote}, nil
}

// shut gives a run that the access of the checks ended its own ending, and any other the one it has: a
// port that is taken waits for a person, and a refusal is left to CI where somebody waits for CI. A run
// that was over its limit is judged too, since what is refused may hang.
func (p *proofs) shut(done Done, e ending) ending {
	ended := done.Uncopied == "" && (done.Over || done.Code > 0 && done.Code < 128)
	switch {
	case ended && p.portBusy(done):
		return ending{kind: endHeld, note: busyNote}
	case p.left() && (ended && done.Refused || e.kind == endHeld && e.note == refusedNote):
		return ending{kind: endUnrun, note: leftNote}
	}
	return e
}

// first puts the note of what was left to CI before the others, which clipping may cut.
func first(whys []string, note string) []string {
	if note == leftNote {
		return slices.Insert(whys, 0, note)
	}
	return append(whys, note)
}

// stopped reads what every command may end with, and leaves the rest to read.
func stopped(done Done, read func(Done) ending) ending {
	switch code := done.Code; {
	case done.Uncopied != "":
		return ending{kind: endHeld, note: "the copy of the tree could not be made: " + done.Uncopied}
	case code < 0:
		return ending{kind: endUnfinished, note: "killed by a signal"}
	case code >= 128:
		return ending{kind: endUnfinished, note: fmt.Sprintf("killed by signal %d", code-128)}
	case code != 0 && done.Refused:
		return ending{kind: endHeld, note: refusedNote}
	case code == 126 || code == 127:
		return ending{kind: endHeld, note: fmt.Sprintf("it could not start, exit %d", code)}
	}
	return read(done)
}

// scriptWay runs a project's verify.sh on the one file, as for a change of it alone.
func (p *proofs) scriptWay(of profile, rows []row, script, name, test string) (way, string, error) {
	s := &scope{files: []string{test}}
	if slices.Contains(of.list("scope"), "map") {
		text, mapped, why, err := p.decided(name, test)
		if err != nil || why != "" {
			return nil, why, err
		}
		s.text, s.mapped = text, mapped
	}
	return func(ctx context.Context, without []string, red bool) (ending, error) {
		root := p.req.Root
		if without != nil {
			root = p.req.Before
		}
		cmd := p.scriptCommand(root, of, rows, s, script)
		cmd.Without, cmd.Keep = without, scriptLines
		return p.start(ctx, cmd, func(done Done) ending { return readScript(name, done, red) })
	}, "", nil
}

// readScript takes a script's own lines for what ran: an exit code alone does not show that the
// file was looked at.
func readScript(name string, done Done, red bool) ending {
	// The whole output is what is quoted; its verdicts are read from the kept lines.
	e := ending{output: done.Output}
	if len(done.Kept) > 0 {
		done.Output = done.Kept
	}
	if text := string(e.output) + "\n" + string(done.Output); done.Code != 0 && (killed.MatchString(text) || killedInShell.MatchString(text)) {
		e.kind, e.note = endUnfinished, "its test process was killed"
		return e
	}
	r := &result{profile: name}
	(&checks{}).scripted(r, done, nil)
	printed := &result{}
	for _, l := range r.lines {
		if !strings.HasPrefix(l.text, name+": verify.sh: ") {
			printed.lines = append(printed.lines, l)
		}
	}
	first := func(state string) string {
		for _, l := range printed.lines {
			if l.state == state {
				return l.text
			}
		}
		return ""
	}
	// A check skipped for want of a tool may be the one that runs the test, whatever the others say.
	missed := ""
	for _, l := range printed.lines {
		if l.state == "skip" && !strings.Contains(l.text, ": skip (scope:") {
			missed = l.text
			break
		}
	}
	switch {
	case done.Code == 3 || r.state() == "incomplete":
		e.kind, e.note = endUnfinished, "its script did not finish"
	// On the change a failed check fails the test, a tool missing beside it or not.
	case !red && done.Code != 0 && first("fail") != "":
		e.kind, e.note = endFailed, first("fail")
	case !red && first("fail") != "" && missed != "":
		e.kind, e.note = endSilent, "the script of "+name+" printed a failed check and exited 0"
	case missed != "":
		e.kind, e.note = endUnrun, "the script of "+name+" skipped "+missed
	case done.Code == 0 && printed.state() == "pass":
		e.kind = endPassed
	case done.Code != 0 && first("fail") != "":
		e.kind, e.note = endFailed, first("fail")
	case done.Code == 2 || done.Code == 0 && first("skip") != "":
		e.kind, e.note = endUnrun, "the script of "+name+" skipped it"
	case done.Code == 0 && first("fail") != "":
		e.kind, e.note = endSilent, "the script of "+name+" printed a failed check and exited 0"
	case done.Code == 0:
		e.kind, e.note = endUnrun, "the script of "+name+" printed no line of a check that passed"
	default:
		e.kind, e.note = endSilent, fmt.Sprintf("the script of %s ended with exit %d and printed no line of a failed check", name, done.Code)
	}
	return e
}

// goWay runs the test functions of one file in its package.
func (p *proofs) goWay(rows []row, test string) (way, string, error) {
	if !strings.HasSuffix(test, "_test.go") {
		return nil, "it is no test file of Go", nil
	}
	// The command runs in the root, whose module does not hold the packages of a nested one.
	for dir := path.Dir(test); dir != "."; dir = path.Dir(dir) {
		if _, ok := p.files[dir+"/go.mod"]; ok {
			return nil, "it belongs to a Go module of its own", nil
		}
	}
	_, _, why, err := p.decided("go", test)
	if err != nil || why != "" {
		return nil, why, err
	}
	text, err := p.read(test)
	if err != nil {
		return nil, "", err
	}
	var names []string
	for _, m := range testFunc.FindAllStringSubmatch(text, -1) {
		if m[1] != "TestMain" {
			names = append(names, m[1])
		}
	}
	if slices.ContainsFunc(rows, func(r row) bool { return r.role == "tests" && r.field == "drop" }) {
		return nil, "the tests of go were dropped by a layer", nil
	}
	args, bad := command(rows, "tests", []string{"go"}, []string{pattern(path.Dir(test))})
	if bad != "" {
		return nil, bad, nil
	}
	args = append(args, "-v", "-run=^("+strings.Join(names, "|")+")$")
	return func(ctx context.Context, without []string, red bool) (ending, error) {
		if len(names) == 0 {
			return ending{kind: endSilent, note: "none of its tests ran: it declares none"}, nil
		}
		cmd := Command{Args: slices.Clone(args), Keep: goLines, Without: without}
		if red {
			// All errors of a build, or one of the test's own file may be left out.
			cmd.Args = append(cmd.Args, "-gcflags=-e")
		}
		if without != nil {
			cmd.Args = append(cmd.Args, "-timeout="+copyTimeout)
		}
		return p.start(ctx, cmd, func(done Done) ending { return readGo(done, test, names, without, red) })
	}, "", nil
}

// readGo reads what go test -v printed of the named tests of a file, in the run without the change
// when red says so.
func readGo(done Done, test string, names, without []string, red bool) ending {
	text := string(done.Output) + "\n" + string(done.Kept)
	if done.Code != 0 && killed.MatchString(text) {
		return ending{kind: endUnfinished, note: "its test process was killed", output: done.Output}
	}
	ends, open := map[string]string{}, false
	for _, m := range endedTest.FindAllStringSubmatch(text, -1) {
		if slices.Contains(names, m[2]) {
			ends[m[2]] = m[1]
		}
	}
	for _, m := range ranTest.FindAllStringSubmatch(text, -1) {
		open = open || slices.Contains(names, m[1]) && ends[m[1]] == ""
	}
	has := func(state string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return ends[n] == state })
	}
	e := ending{kind: endSilent, note: "none of its tests ran", output: done.Output}
	made := unmade.FindStringSubmatch(text)
	switch {
	case done.Code == 0:
		if has("PASS") && !has("FAIL") {
			e.kind, e.note = endPassed, "it passes without the change too"
		}
	case made != nil && !red:
		e.note = "it could not be set up: " + compiledAt.FindString(text)
		if made[1] == "build" {
			e.kind, e.note = endFailed, "it does not build: "+compiledAt.FindString(text)
		}
	case made != nil:
		// An error in the test's own file is its own; one elsewhere counts only when it misses a
		// package that was put back: code of the base may not build for a dependency the change raised.
		own := errorIn(text, test)
		e.elsewhere = !own
		if namesPutBack(text, without) || own && made[1] == "build" {
			e.kind, e.note = endFailed, "it does not build without the change"
		} else {
			e.note = "it could not be set up without the change: " + compiledAt.FindString(text)
		}
	case has("FAIL"):
		e.kind, e.note = endFailed, "--- FAIL of a test of the file"
		if m := failedAt.FindStringSubmatch(text); m != nil {
			e.note = m[1]
		} else {
			for _, n := range names {
				if ends[n] == "FAIL" {
					e.note = "--- FAIL: " + n
					break
				}
			}
		}
	case open && strings.Contains(text, "test timed out after"):
		e.kind, e.note = endFailed, "it did not finish"
		if !red {
			limit := ""
			if without != nil {
				limit = " in " + copyTimeout
			}
			e.note += limit + " run by itself"
		}
	case open:
		e.kind, e.note = endFailed, "the test process ended in it"
	case len(ends) > 0:
		e.note = "the run failed, though no test of the file did"
	}
	return e
}

// errorIn reports whether an error of go stands at a line of the file.
func errorIn(text, file string) bool {
	return regexp.MustCompile(`(?m)(?:^|\s|\./|<tree>/)` + regexp.QuoteMeta(file) + `:\d+`).MatchString(text)
}

// namesPutBack says whether a set-up that failed names a package whose code was put back, such as
// one the change adds. The header and the last line name the test's own package whatever happened.
func namesPutBack(text string, without []string) bool {
	var said []string
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "# ") && !strings.HasPrefix(line, "FAIL") {
			said = append(said, line)
		}
	}
	rest := strings.Join(said, "\n")
	for _, name := range without {
		if dir := path.Dir(name); strings.HasSuffix(name, ".go") && dir != "." &&
			regexp.MustCompile(`(?m)/`+regexp.QuoteMeta(dir)+`($|[^\w./~-])`).MatchString(rest) {
			return true
		}
	}
	return false
}
