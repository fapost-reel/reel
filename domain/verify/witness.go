package verify

// The witness of a test of node, php or shell. A runner's exit code says that something failed, not
// that the test did, so what a test came to is read from the runner's report for programs, and never
// from what was printed. At any doubt the test is not proved: a false red would be a false proof.

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// runLimit is copyTimeout, the limit of one run of a test, as a runner of commands takes it.
const runLimit = 3 * time.Minute

// witnessed are the profiles whose tests are read from a report.
var witnessed = map[string]func(p *proofs, name string, rows []row, test string) (way, string, error){
	"node": (*proofs).nodeWay, "php": (*proofs).phpWay, "shell": (*proofs).shellWay,
}

// absent shows that something the test needs is not there, that a run was cut short, or that code
// broke where the test asserts: a failure that shows it may say nothing of the change. An assertion can
// wrap such an error, so it is looked for in the whole text.
var absent = regexp.MustCompile(`(?im)Cannot find (module|package)|Could not locate module|Failed to resolve (import|entry)|` +
	`Failed to load url|ERR_MODULE_NOT_FOUND|(Class|Interface|Trait|Enum|Attribute class) "[^"\n]*" not found|Call to undefined function|` +
	`No application encryption key|could not find driver|Failed opening required|failed to open stream|` +
	`No such file or directory|ENOENT|command not found|Connection refused|ECONNREFUSED|ECONNRESET|Exceeded timeout of|` +
	`(Test|Hook) timed out in|^TIMEOUT |Killed: 9|Allowed memory size|heap out of memory|SIGKILL|Worker exited unexpectedly|` +
	`unbound variable|syntax error|permission denied|operation not permitted|EPERM|EACCES|can't open|: not found\b|No module named|` +
	`\b(Type|Reference|Syntax|Range|ArgumentCount)Error\b|is not a (function|constructor)|is not (defined|iterable)|Cannot read propert|` +
	`promise rejected|Rejected to value|Call to (undefined|a member function|private|protected)|Undefined (constant|variable|property|array key)|` +
	`exception occurred during the last request`)

// thrown shows an assertion about an error, which does not say which one came: code that is not there
// throws too. It is looked for in the message alone: a stack names
// functions of the runner.
var thrown = regexp.MustCompile(`(?i)throw|\bexception\b|instance of|instanceof|\brejects\b|Target class \[[^\]\n]*\] does not exist|\[\w*Error: |must be a (function|class|constructor)|Matcher error`)

// compares is a failed comparison of values, as each runner words it: the one kind of assertion that is
// a red. A list of what is doubtful is never whole, so what is not known here is not proved. What is
// received is a value that is shown whole, since a part left out could be an answer 5xx.
var compares = regexp.MustCompile(`^AssertionError: expected ` + scriptValue + ` to (be .+ // Object\.is equality|be (true|false|null|undefined|truthy|falsy|NaN)|(deeply |strictly )?equal .+)(\n|$)|` +
	`^AssertionError \[ERR_ASSERTION\]: Expected values to be (strictly|loosely|strictly deep-|loosely deep-)[ -]?equal:|` +
	`^(Error: )?expect\(received\)(\.resolves)?\.(toBe|toEqual|toStrictEqual)\(expected\)|` +
	`^(Error: )?expect\(received\)(\.resolves)?\.(toBeTruthy|toBeFalsy|toBeNull|toBeUndefined|toBeNaN)\(\)|` +
	`^assert\.(equal|strictEqual|deepEqual|deepStrictEqual)\(received, expected\)(\n|$)|` +
	`(?m:^Failed asserting that (` + phpValue + ` (is (identical to .+|true|false|null)|matches expected .+)|two (strings|arrays|objects) are (equal|identical)|` +
	`actual size \d+ matches expected size \d+)\.$)|` +
	`^Expected response status code \[\d+\] but received \d+\.`)

const (
	scriptValue = `(-?\d[\d.]*(e[+-]?\d+)?|-?Infinity|NaN|true|false|null|undefined|'[^'\n…]*'|\[[^\n…()]*\]|\{[^\n…()]*\})`
	phpValue    = `(-?\d[\d.]*(E[+-]?\d+)?|-?INF|NAN|true|false|null|'[^'\n]*')`
)

// server shows an answer 5xx, which a server gives when the code before the change breaks in it. Any such
// number counts, also one that is expected or is no status.
var server = regexp.MustCompile(`(?i)\b5\d\d\b|Server Error|Service Unavailable|Bad Gateway|Gateway Time-?out`)

// bases are test files of PHP that other tests may extend.
var bases = []string{"Abstract*.php", "Base[A-Z]*.php"}

// framed is a line of the stack as Pest writes it, which is not set in.
var framed = regexp.MustCompile(`^at \S.*:\d+$`)

// data are the files that stay in the copy and run nothing, and tests other than the one that is run.
var data = []string{"*.json", "*.txt", "*.xml", "*.yml", "*.yaml", "*.csv", "*.html", "*.md", "*.snap", "*.sql",
	"*.test.*", "*.spec.*", "*Test.php", "*.t.sh", "*_test.go"}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()].|\x1b.`)

// tested is what a report says of the tests of one file.
type tested struct {
	passed, skipped int
	failures        []failure
	// loadError is why the file did not load.
	loadError string
	// success is the report's own word that nothing failed.
	success bool
	// strange is what Reel does not know in the report; unfinished says that a test was cut short.
	strange, unfinished string
}

type failure struct {
	name, text string
	// messages are what it says without the name of the test, nil where a report has only a code.
	messages []string
	// asserted says that it is an assertion of the test; doubt is why it is no proof whatever it says.
	asserted bool
	doubt    string
}

// reported reads how a command that writes a report ended, and leaves the rest to read.
func reported(done Done, program string, read func(Done) ending) ending {
	switch code := done.Code; {
	case done.Uncopied != "":
	case done.Over:
		return ending{kind: endUnrun, note: "it did not finish in " + copyTimeout}
	case done.Refused && (code > 0 && code < 128 || code == 255):
		return ending{kind: endHeld, note: refusedNote}
	// No set-up of a runner that could not start is the change's, so no person is asked.
	case code == 126 || code == 127:
		return ending{kind: endUnrun, note: fmt.Sprintf("%s could not start, exit %d", program, code)}
	// PHP's own exit at a fatal error, and no signal.
	case code == 255:
		return read(done)
	}
	return stopped(done, read)
}

// witness is what a runner's run of one test file came to, by the first of these that fits. red says
// that this is the run without the change.
func (p *proofs) witness(test, program string, done Done, red bool, found tested, readable bool) ending {
	code, e := done.Code, ending{kind: endUnrun, output: done.Output}
	unrun := func(format string, args ...any) ending {
		e.note = fmt.Sprintf(format, args...)
		return e
	}
	refused := func(text string) bool {
		return slices.ContainsFunc(strings.Split(plain(text), "\n"), func(l string) bool { return Refusal([]byte(l)) })
	}
	results := found.passed + found.skipped + len(found.failures)
	switch {
	case code != 0 && (refused(found.loadError) || slices.ContainsFunc(found.failures, func(f failure) bool { return refused(f.text) })):
		e.kind, e.note = endHeld, refusedNote
	case found.unfinished != "":
		e.kind, e.note = endUnfinished, found.unfinished
	case code > 2:
		return unrun("%s ended with exit %d", program, code)
	case !readable:
		first, _, _ := strings.Cut(strings.TrimSpace(p.cleared(string(done.Output))), "\n")
		return unrun("%s wrote no report that can be read: %s", program, first)
	case found.strange != "":
		return unrun("the report of %s has what Reel does not know: %s", program, p.cleared(found.strange))
	case results == 0 && found.loadError == "":
		return unrun("%s ran no test of the file", program)
	case code == 0 && found.passed > 0 && len(found.failures) == 0 && found.success:
		e.kind = endPassed
		if red {
			e.note = "it passes without the change too"
		}
	case code != 0 && len(found.failures) > 0:
		var why, said, beside string
		if red {
			beside = p.beside(test)
		}
		for _, f := range found.failures {
			doubt := cmp.Or(p.doubt(f, red), beside)
			if doubt == "" {
				e.kind, e.note = endFailed, p.quote(f)
				return e
			}
			if why == "" {
				why, said = doubt, p.quote(f)
			}
		}
		return unrun("%s: %s", why, said)
	case code != 0 && found.loadError != "":
		return unrun("the file could not be loaded: %s", p.head(found.loadError))
	case found.passed == 0 && len(found.failures) == 0 && found.skipped > 0:
		return unrun("all of its tests were skipped")
	default:
		return unrun("the exit code and the report of %s disagree", program)
	}
	return e
}

// doubt is why a failure is no proof, "" for one without doubt. Without the change only a comparison of
// values is one; with it any assertion that fails is a failure of the test.
func (p *proofs) doubt(f failure, red bool) string {
	said := strings.Join(f.messages, "\n")
	switch {
	case f.doubt != "":
		return f.doubt
	case !f.asserted:
		return "it is an error and no assertion"
	case absent.MatchString(plain(said)):
		return "it shows code or a set-up that is absent"
	case slices.ContainsFunc(f.messages, func(m string) bool { return thrown.MatchString(p.head(m)) }):
		return "it is about an error, which code that is absent gives too"
	case red && slices.ContainsFunc(f.messages, func(m string) bool { return server.MatchString(p.head(m)) }):
		return "it shows an answer 5xx, which code that breaks gives too"
	case red && slices.ContainsFunc(f.messages, func(m string) bool { return !compares.MatchString(p.head(m)) }):
		return "it is no comparison of values, so it may be code that broke"
	}
	return ""
}

// beside is why no failure without the change is a proof: the change edits what the test is run by or
// helped by, which stays in the copy and may not fit the code before it.
func (p *proofs) beside(test string) string {
	for _, name := range p.req.Changed {
		if name == test || strings.HasPrefix(name, ".ai/") || !stays(test, name, true) {
			continue
		}
		if base := path.Base(name); matches(base, otherSetUp...) || matches(base, bases...) || !matches(base, data...) {
			return "the change edits " + quoted(name) + ", which stays and may not fit the code before the change"
		}
	}
	return ""
}

func (p *proofs) quote(f failure) string {
	if text := p.head(f.text); text != "" {
		return text
	}
	return p.cleared(f.name)
}

// cleared is a text of a run as a note may quote it, cleared as a whole.
func (p *proofs) cleared(text string) string {
	text = plain(text)
	if p.req.Clean != nil {
		text = p.req.Clean(text)
	}
	return text
}

// head is the message of a text of a report: the text cleared, and cut where its stack begins.
func (p *proofs) head(text string) string {
	var out []string
	for line := range strings.SplitSeq(p.cleared(text), "\n") {
		frame := strings.HasPrefix(line, "    ") && strings.HasPrefix(strings.TrimLeft(line, " "), "at ")
		if frame || framed.MatchString(line) || strings.HasPrefix(line, "/") || strings.HasPrefix(line, "<tree>/") {
			break
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// plain is a text without colors and control characters. They go first: they could split a secret or
// a word that is looked for.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, ansi.ReplaceAllString(text, ""))
}

// notAsked is why a test of a profile is not run: the profile's checks were dropped, or a map leaves it
// to CI: its own, a layer's over it, or that of a profile whose tests it covers.
func (p *proofs) notAsked(profile string, rows []row, test string) (why string, err error) {
	if slices.ContainsFunc(rows, func(r row) bool { return r.role == "tests" && r.field == "drop" }) {
		return "the tests of " + profile + " were dropped by a layer", nil
	}
	if p.req.FullRun != "ci" {
		return "", nil
	}
	var texts []string
	for _, owner := range p.mapOwners(profile) {
		text, err := p.read(".ai/verify/" + owner + ".map")
		if err != nil {
			return "", err
		}
		texts = append(texts, text)
	}
	if mapped := decide(strings.Join(texts, "\n"), []string{test}); len(mapped) == 1 && mapped[0].words == "-" {
		return "the map leaves it to CI", nil
	}
	return "", nil
}

// named is the command of the tests of a table, "" for none.
func named(rows []row) (command string) {
	for _, r := range rows {
		if r.role == "tests" && r.field == "command" {
			command = r.value
		}
	}
	return command
}

// witnessWay runs a command of one test file and takes the report of its runner. root is where the
// tree of that run lies.
func (p *proofs) witnessWay(test, program string, m *module, args []string, set func(*Command), read func(done Done, root string) (tested, bool)) way {
	return func(ctx context.Context, without []string, red bool) (ending, error) {
		root := p.req.Root
		if without != nil {
			root = p.req.Before
		}
		cmd := m.command(slices.Clone(args))
		cmd.Without, cmd.Limit, cmd.Report = without, runLimit, true
		if set != nil {
			set(&cmd)
		}
		return p.start(ctx, cmd, func(done Done) ending {
			found, readable := read(done, root)
			return p.witness(test, program, done, red, found, readable)
		})
	}
}

// isFile says whether what a report names is the file of the tree at root. macOS names /private/var
// as /var too.
func isFile(name, root, file string) bool {
	return strings.TrimPrefix(name, "/private") == strings.TrimPrefix(path.Join(root, file), "/private")
}
