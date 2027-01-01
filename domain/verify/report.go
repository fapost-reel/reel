package verify

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
)

// Verdict is what the checks came to.
type Verdict string

const (
	Passed  Verdict = "passed"
	Failed  Verdict = "failed"
	Blocked Verdict = "blocked"
	// TimedOut and Unfinished say that a check did not finish: nothing is judged, and it is run again.
	TimedOut   Verdict = "timed out"
	Unfinished Verdict = "unfinished"
)

// Report is what the checks said.
type Report struct {
	Verdict Verdict
	results []*result
	notes   []string
	// late says that the time of the checks ran out, whatever their lines say.
	late bool
	// unchecked says that nothing passed and a profile is one Reel does not know.
	unchecked bool
	// contained says that the checks were to run in a container, so the sandbox refused nothing.
	contained bool
}

// line is one result line, "<profile>: <check>: <state> (<note>)".
type line struct {
	state, text, check string
	// note is what the text says in brackets.
	note string
	took
	// old says that the check was red without the change too.
	old bool
	// unrun is the name of a check that could not run here because its program is not there.
	unrun string
}

// result is what one profile came to.
type result struct {
	profile string
	lines   []line
	// output is what its commands wrote.
	output []byte
	// covers says that the profile checks something, needsTool that a tool it needs for that is
	// not there.
	covers, needsTool bool
	// empty says that the project has not every check of the profile, documents that a narrowed run
	// has nothing but documents to check.
	empty, documents bool
	// unknown says that Reel does not run the profile.
	unknown bool
	// hook says that the lines are a script's of the project and no profile's, of names the script.
	hook bool
	of   string
	// unread says that the line is of a change no check reads, carried that it is of checks passed
	// before: neither is of a profile.
	unread, carried bool
	// dropped says that the layers left none of its checks.
	dropped bool
	// clock gives a line the time of its commands while the profile runs, nil otherwise.
	clock *meter
}

func (r *result) line(check, state, note string) {
	text := r.profile + ": " + check + ": " + state
	if note != "" {
		text += " (" + note + ")"
	}
	r.lines = append(r.lines, line{state: state, text: text, check: check, note: note, took: r.clock.take()})
}

func (r *result) skip(check, why string) { r.line(check, "skip", why) }

// lacking is a check skipped for want of a program. Only where the search for it found none (gone) is the
// check named as what could not run here.
func (r *result) lacking(check, why string, gone bool) {
	r.skip(check, why)
	r.needsTool = true
	if gone {
		r.lines[len(r.lines)-1].unrun = r.profile + ": " + check
	}
}

// notFound says that the shell searched for a program and found none. Any other failed end, as of a shell that
// could not start, proves nothing.
func notFound(search Done) bool { return search.Code == 1 && !search.Refused && !search.Late }

// state is the worst of the states of the profile's lines, by the order of a verdict.
func (r *result) state() string {
	for _, state := range []string{"fail", "blocked", "incomplete", "pass", "left"} {
		for _, l := range r.lines {
			if l.state == state {
				return state
			}
		}
	}
	return "skip"
}

const refusedNote = "the sandbox or the closed network refused it"

// judge is the verdict of one check of a module.
func (c *checks) judge(r *result, check, note string, done Done) {
	refused, late := c.refusal()
	r.output = append(r.output, done.Output...)
	switch {
	// What was refused and then hung would hang again.
	case c.refusable() && done.Late && done.Refused:
		c.late = true
		r.line(check, "blocked", late)
	// First: a command that traps the interrupt may exit as if it had passed.
	case done.Late:
		c.outOfTime(r, check)
	case done.Code == 0:
		r.line(check, "pass", note)
	case done.Code < 0:
		r.line(check, "incomplete", "killed by a signal, "+note)
	case done.Code >= 128:
		r.line(check, "incomplete", fmt.Sprintf("killed by signal %d, %s", done.Code-128, note))
	case c.portBusy(done):
		r.line(check, "blocked", busyNote)
	case done.Refused:
		c.refuse(r, check, refused)
	case done.Code == 126 || done.Code == 127:
		r.line(check, "blocked", fmt.Sprintf("it could not start, exit %d", done.Code))
	default:
		r.line(check, "fail", note)
	}
}

// outOfTime says that a check did not run to its end, or at all, for want of time.
func (c *checks) outOfTime(r *result, check string) {
	c.late = true
	r.line(check, "incomplete", "out of time")
}

// printed is what a script wrote between two lines of its checks: any words, a refusal, a busy port.
type printed struct {
	met
	words bool
}

// scriptRun reads what a script writes, check by check: what a check writes stands before its line, as
// Jig's library has it, and lines one after another are all of what stands before the first of them.
type scriptRun struct {
	profile string
	lines   []line
	// met is what each of lines met. last is what was written before the last of them, now what was after it.
	met       []met
	last, now printed
	// bare says that a check that ran had its line ahead of anything written.
	bare bool
	// count is how many lines there were of each state.
	count map[string]int
}

// linesKept bounds the lines of a script that are kept of each state, the first of them.
const linesKept = 1000

func (s *scriptRun) see(written []byte, refused, busy bool) {
	text := strings.TrimRight(string(written), "\r\n")
	// What is left to CI is Reel's to say, and a row of the verification may rest on it.
	_, left := artifacts.LeftName(text)
	m := verdictLine.FindStringSubmatchIndex(text)
	check, own := strings.CutPrefix(text, s.profile+": ")
	if left || !own || m == nil {
		s.now.see(refused, busy)
		s.now.words = s.now.words || strings.TrimSpace(text) != ""
		return
	}
	check = check[:max(0, m[0]-len(s.profile)-2)]
	state := text[m[2]:m[3]]
	s.bare = s.bare || state != "skip" && s.last == printed{} && s.now == printed{}
	if s.now != (printed{}) {
		s.last, s.now = s.now, printed{}
	}
	if s.count == nil {
		s.count = map[string]int{}
	}
	if s.count[state]++; s.count[state] > linesKept {
		return
	}
	note := ""
	if m[4] >= 0 {
		note = text[m[4]+len(" (") : m[5]-len(")")]
	}
	s.lines = append(s.lines, line{state: state, text: text, check: check, note: note})
	it := s.last.met
	it.see(refused, busy)
	s.met = append(s.met, it)
}

// apart is what each check met, as only counts it, or nil where the order of the output does not tell: a
// refusal stands after the last line, or in no place at all, or the lines stand before what they are of.
func (s *scriptRun) apart(only func(met) met) (out []met) {
	if s == nil || only(s.now.met) != (met{}) || s.bare && s.now.words {
		return nil
	}
	for _, m := range s.met {
		out = append(out, only(m))
	}
	if !slices.ContainsFunc(out, func(m met) bool { return m != met{} }) {
		return nil
	}
	return out
}

// scripted takes the lines a script printed and judges it by its exit code, as Jig does. heard is what
// was read of the script as it ran, nil where only its output is there.
func (c *checks) scripted(r *result, done Done, heard *scriptRun) {
	// One script is one time, however many lines it printed.
	spent := r.clock.take()
	r.output = append(r.output, done.Output...)
	read := heard
	if read == nil {
		read = &scriptRun{profile: r.profile}
		for text := range strings.SplitSeq(string(done.Output), "\n") {
			read.see([]byte(text), false, false)
		}
	}
	r.lines = read.lines
	// own says what the script's lines do not.
	own := func(state, note string) {
		for _, l := range r.lines {
			if l.state == state {
				return
			}
		}
		r.line("verify.sh", state, note)
	}
	// shut turns the failed checks that met a refusal or a busy port, or else the script, into what that
	// makes of them. Where nobody can tell which check met it, none is taken for a fault.
	shut := func() {
		only := func(m met) met { return met{m.refused, m.busy && c.req.Access == "open"} }
		set := func(res *result, check string, m met) {
			if m.busy {
				res.line(check, "blocked", busyNote)
				return
			}
			note, _ := c.refusal()
			c.refuse(res, check, note)
		}
		whole, apart, found := only(met{done.Refused, done.Busy}), heard.apart(only), false
		for i, l := range r.lines {
			if l.state != "fail" {
				continue
			}
			found = true
			m := whole
			if apart != nil {
				m = apart[i]
			}
			if m == (met{}) {
				continue
			}
			said := &result{profile: r.profile}
			set(said, l.check, m)
			r.lines[i] = said.lines[0]
		}
		if !found {
			set(r, "verify.sh", whole)
		}
	}
	switch code := done.Code; {
	case done.Late:
		c.late = true
		if _, late := c.refusal(); c.refusable() && done.Refused {
			own("blocked", late)
		} else {
			own("incomplete", "out of time")
		}
	case code == 0:
		if len(r.lines) == 0 {
			own("pass", "")
		}
	case code == 2:
		if len(r.lines) == 0 {
			own("skip", "")
		}
		// A skip by scope is no gap; any other is a tool that is not there.
		for _, l := range r.lines {
			r.needsTool = r.needsTool || !strings.Contains(l.text, ": skip (scope:")
		}
		r.needsTool = r.needsTool && r.covers
	case code < 0:
		own("incomplete", "killed by a signal")
	case code == 3:
		own("incomplete", "it says it did not finish")
	case code >= 128:
		own("incomplete", fmt.Sprintf("killed by signal %d", code-128))
	case c.portBusy(done) || done.Refused:
		shut()
	case code == 126 || code == 127:
		own("blocked", fmt.Sprintf("it could not start, exit %d", code))
	default:
		own("fail", fmt.Sprintf("exit %d", code))
	}
	if spent.how != "" && len(r.lines) > 0 {
		r.lines[0].took = spent
		r.share(0)
	}
}

// judge gives the verdict of all: a fail is repaired whatever else happened, then what only a
// person can mend, then what is run again.
func (r *Report) judge() {
	count := map[string]int{}
	needsTool := false
	for _, p := range r.results {
		// A script that passed checks nothing for a profile whose tool is missing.
		if !p.hook || p.state() != "pass" {
			count[p.state()]++
		}
		needsTool = needsTool || p.needsTool || p.empty && !slices.ContainsFunc(p.lines, func(l line) bool { return p.byScope(l) })
	}
	switch {
	case count["fail"] > 0:
		r.Verdict = Failed
	case count["blocked"] > 0:
		r.Verdict = Blocked
	case r.late:
		r.Verdict = TimedOut
	case count["incomplete"] > 0:
		r.Verdict = Unfinished
	// Nothing was checked and a tool is missing: that is no pass.
	case needsTool && count["pass"] == 0:
		r.Verdict = Blocked
	default:
		r.Verdict = Passed
	}
}

// byScope says that the change needs nothing of a check. One that a layer dropped is such a check
// only for a change of documents: code that it would have read was not checked.
func (r *result) byScope(l line) bool {
	return strings.Contains(l.text, ": skip (scope:") && (r.documents || !strings.Contains(l.text, ": skip (scope: dropped by "))
}

// saysWhatWasNotChecked marks a report in which nothing passed and Reel does not know a profile: the
// project goes on, and nothing says its work was checked.
func (r *Report) saysWhatWasNotChecked() {
	var unknown []string
	for _, p := range r.results {
		switch {
		case p.unknown:
			unknown = append(unknown, p.profile)
		case !p.hook && !p.unread && p.state() == "pass":
			return
		}
	}
	if len(unknown) == 0 || r.Verdict != Passed {
		return
	}
	r.unchecked = true
	noun := "profile"
	if len(unknown) > 1 {
		noun = "profiles"
	}
	r.notes = append(r.notes, fmt.Sprintf("Reel checked nothing itself: it does not run the %s %s.", noun, strings.Join(unknown, ", ")))
}

// cannotRun are the names of what could not run here: checks whose program is missing, and nothing that began.
// What the sandbox refused is none: a fault may stand beside the refusal, and what was printed does not tell
// the two apart.
func (r Report) cannotRun() (out []string) {
	for _, p := range r.results {
		for _, l := range p.lines {
			if l.unrun != "" {
				out = append(out, l.unrun)
			}
		}
	}
	return out
}

// Lines are the result lines, one for each check.
func (r Report) Lines() (out []string) {
	for _, p := range r.results {
		for _, l := range p.lines {
			out = append(out, oneLined(l.text))
		}
	}
	return out
}

// summary counts the profiles as `jig verify` does, "" for a report of scripts alone.
func (r Report) summary() string {
	count := map[string]int{}
	profiles := 0
	for _, p := range r.results {
		if !p.hook && !p.unread && !p.carried {
			count[p.state()]++
			profiles++
		}
	}
	if profiles == 0 && len(r.results) > 0 {
		return ""
	}
	out := fmt.Sprintf("verify: %d profiles, %d pass, %d fail, %d skip, %d incomplete",
		profiles, count["pass"], count["fail"], count["skip"], count["incomplete"])
	if count["blocked"] > 0 {
		out += fmt.Sprintf(", %d blocked", count["blocked"])
	}
	if count["left"] > 0 {
		out += fmt.Sprintf(", %d left to CI", count["left"])
	}
	return out
}

// text is the section: the lines, the output of the profiles that show says to quote, the summary and
// the notes. Output is set in by four blanks: no line of it passes for a heading or a verdict.
func (r Report) text(show func(*result) bool) string {
	var body strings.Builder
	out := ownWords{&body}
	for _, l := range r.Lines() {
		out.WriteString(l + "\n")
	}
	for _, p := range r.results {
		if len(bytes.TrimSpace(p.output)) == 0 || !show(p) {
			continue
		}
		name := p.profile
		if p.of != "" {
			name += ": " + p.of
		}
		fmt.Fprintf(&out, "\nOutput of %s:\n\n", name)
		for _, l := range strings.Split(strings.TrimRight(string(p.output), "\n"), "\n") {
			out.WriteString("    " + l + "\n")
		}
	}
	if summary := r.summary(); summary != "" {
		out.WriteString("\n" + summary + "\n")
	}
	for _, note := range r.notes {
		out.WriteString("\n" + note + "\n")
	}
	old := slices.ContainsFunc(r.results, func(p *result) bool { return slices.ContainsFunc(p.lines, func(l line) bool { return l.old }) })
	if old {
		out.WriteString("\n" + oldAdvice + "\n")
	}
	// Blocked by nothing but old reds, the advice about a refusal would say nothing true.
	other := slices.ContainsFunc(r.results, func(p *result) bool {
		return slices.ContainsFunc(p.lines, func(l line) bool { return l.state == "blocked" && !l.old })
	})
	// The advice is of a check that was refused, and no script's.
	refusedScript := func(p *result) bool { return p.hook && p.state() == "blocked" }
	if r.Verdict == Blocked && (!old || other) && !r.contained && r.results[0].profile != "tree" && !r.unproved() && !slices.ContainsFunc(r.results, refusedScript) {
		out.WriteString("\nWhat the sandbox refuses a repair does not mend. For later runs, `verify.full_run: ci` and a line with `-` in " +
			".ai/verify/<profile>.map leave such a check to CI.\n")
	}
	// Nothing but this says what could not run here.
	if lines := artifacts.CannotRunLines(r.cannotRun()); lines != "" {
		body.WriteString("\n" + lines + "\n")
	}
	return body.String()
}

// ownWords writes what a section says, names of the project among it, so that no line of it reads as Reel's
// own word of what could not run here.
type ownWords struct{ to *strings.Builder }

func (w ownWords) WriteString(s string) (int, error) {
	return w.to.WriteString(artifacts.NotOfCannotRun(s))
}

func (w ownWords) Write(p []byte) (int, error) { return w.WriteString(string(p)) }

// oneLined keeps a line one line, whatever name it holds.
func oneLined(s string) string { return strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(s) }

// It says what was seen and not whose fault it is, which two runs cannot prove.
const oldAdvice = "A check marked \"" + artifacts.OldWords + "\" failed with the same words in a copy of the tree without the change, " +
	"so it was not sent to repair. Its output says what it needs, most often a program of this Mac that is missing or too old: mend that, " +
	"then press \"Verify again\". If the change is at fault after all, or mending this is its task, send it back instead."

// unproved says that what a person is asked about is a test that was not proved: the hint about
// what the sandbox refuses a check would not mend it.
func (r Report) unproved() bool {
	return slices.ContainsFunc(r.results, func(p *result) bool {
		return (p.profile == riskProfile || p.profile == bugProfile) && p.state() == "blocked"
	})
}

// Section is what stands under "## Checks run by Reel".
func (r Report) Section() string {
	return r.text(func(p *result) bool { return p.state() != "pass" && p.state() != "skip" })
}

// Log is the section with the output of every check.
func (r Report) Log() string { return r.text(func(*result) bool { return true }) }

// Differs is the report of a tree that is not the one of the change: something was left in it since, and
// checks over it would say nothing of the change. A person looks: what lies there may be theirs.
func Differs(paths []string) Report {
	tree := &result{profile: "tree"}
	tree.line("files differ from the change", "blocked", strings.Join(paths, ", "))
	return Report{Verdict: Blocked, results: []*result{tree}}
}

// Changed adds that the checks changed files of the tree, which fails them: what is sent is what was
// checked, so the change has to hold what they write.
func (r *Report) Changed(paths []string) {
	tree := &result{profile: "tree"}
	tree.line("files changed by the checks", "fail", strings.Join(paths, ", "))
	r.results = append(r.results, tree)
	r.Verdict = Failed
}

var refusals = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(bind|listen|connect)\b.*(operation not permitted|\bEPERM\b)`),
	regexp.MustCompile(`(?i)(operation not permitted|\bEPERM\b).*\b(bind|listen|connect)\b`),
	regexp.MustCompile(`/dev/ptmx.*(operation not permitted|\bEPERM\b)|(operation not permitted|\bEPERM\b).*/dev/ptmx`),
	regexp.MustCompile(`sandbox_apply: Operation not permitted`),
	// A place closed to the node, a module cache in the home folder among them.
	regexp.MustCompile(`(?i)/(Users|Volumes|tmp|var/folders)/[^:'"]*['"]?: operation not permitted`),
	regexp.MustCompile(`(?i)operation not permitted, \w+ '(/private)?/(Users|Volumes|tmp|var/folders)/`),
	regexp.MustCompile(`dial (tcp|udp).*no such host|getaddrinfo ENOTFOUND|Could not resolve host`),
	// security names no sandbox for a Keychain it is not let make; the words alone are of many faults.
	regexp.MustCompile(`SecKeychainCreate .*: One or more parameters passed to a function were not valid\.`),
	// A database of PHP, and a manager that may fetch nothing, say it their own way.
	regexp.MustCompile(`SQLSTATE\[\w+\] \[2002\] Operation not permitted|connection to server .* failed: Operation not permitted`),
	regexp.MustCompile(`Network access disabled by the environment`),
	// python names no port it may not open, and a path only of one it may not reach.
	regexp.MustCompile(`PermissionError: \[Errno 1\] Operation not permitted(: '(/private)?/(Users|Volumes|tmp|var/folders)/[^']*')?(\s|\x1b\[[\d;]*m)*$`),
	regexp.MustCompile(`nodename nor servname provided`),
	// Ruby names what it did to the path, Rust the number of the error: 1 is EPERM, 13 a right of a file.
	regexp.MustCompile(`Operation not permitted @ \w+ - (\([^,]+, |\()?(/private)?/(Users|Volumes|tmp|var/folders)`),
	regexp.MustCompile(`Os \{ code: 1, kind: PermissionDenied, message: "Operation not permitted" \}|Operation not permitted \(os error 1\)`),
	// Foundation names the error of the system, and Swift's build system and LLVM's tools only what it means.
	regexp.MustCompile(`NSPOSIXErrorDomain Code=1 "Operation not permitted"`),
	regexp.MustCompile(`^(\x1b\[[\d;]*m)*error: (\x1b\[[\d;]*m)*(permissionDenied|Operation not permitted)(\s|\x1b\[[\d;]*m)*$`),
}

// noise is what Apple's tools say in a node beside a build that goes on all the same.
var noise = []byte("xcrun_db")

// Refusal reports whether a line of output shows the sandbox or the closed network saying no.
func Refusal(line []byte) bool {
	if bytes.Contains(line, noise) {
		return false
	}
	for _, shape := range refusals {
		if shape.Match(line) {
			return true
		}
	}
	return false
}

var (
	listening = regexp.MustCompile(`(?i)(^|[^\w/.-])(bind|listen)\b`)
	dialing   = regexp.MustCompile(`(?i)\bconnect(ion)?\b`)
	loopback  = regexp.MustCompile(`(?i)\blocalhost\b|\b127\.\d+\.\d+\.\d+\b|::1\b`)
	// inFile is a socket that is a file, which no port of this Mac opens.
	inFile = regexp.MustCompile(`(?i)\bunix(packet)?\b|\.sock\b|\b(listen|connect|bind) EPERM\b[^\n]*\s/`)
)

// PortRefusal reports whether a line of output shows that a port of this Mac was refused: listening on one,
// or a connection to this Mac itself. Opening the ports mends neither the internet, a folder nor a socket
// that is a file.
func PortRefusal(line []byte) bool {
	denied := bytes.Contains(bytes.ToLower(line), []byte("operation not permitted")) || eperm.Match(line)
	return denied && Refusal(line) && !inFile.Match(line) && (listening.Match(line) || dialing.Match(line) && loopback.Match(line))
}

var eperm = regexp.MustCompile(`\bEPERM\b`)

// Document is the verification Reel writes: its own front matter and section, and then what the
// agent wrote, when one ran. An agent's report that names no result is left as it is, for the check
// of its form to refuse.
func Document(r Report, agent []byte) []byte {
	result := "failed"
	var said []byte
	// rows is the agent's count of its rows, which its result is checked against.
	rows := ""
	if agent != nil {
		doc := jigformat.ParseDocument(agent)
		claimed, _ := doc.Get("result")
		if claimed != "passed" && claimed != "failed" && claimed != "unproven" {
			return agent
		}
		if r.Verdict == Passed {
			result = claimed
		}
		said = bytes.TrimSpace(doc.Body())
		n, _ := doc.Get("judged")
		if _, err := strconv.Atoi(n); err == nil {
			rows = "\njudged: " + n
		}
	}
	checks, left := string(r.Verdict), r.Left()
	// Nothing passed is no pass, whether Reel does not know a profile or left all of it to CI.
	if r.Verdict == Passed && (r.unchecked || len(left) > 0 && !r.passedAny()) {
		checks = "none"
	}
	if len(left) > 0 {
		checks += fmt.Sprintf("\nleft_to_ci: %d", len(left))
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "---\nresult: %s\nchecks: %s%s\n---\n\n## Checks run by Reel\n\n%s", result, checks, rows, r.Section())
	if len(said) > 0 {
		fmt.Fprintf(&out, "\n## The agent's report\n\n%s\n", said)
	}
	return out.Bytes()
}
