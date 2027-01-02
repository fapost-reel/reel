// Package verify runs a project's checks as `jig verify` does, over a tree it is given and with a
// runner it is given: it knows neither git nor the sandbox.
package verify

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Request is what the checks of one attempt are run by.
type Request struct {
	// Profiles are the project's, generic first. FullRun is verify.full_run.
	Profiles []string
	FullRun  string
	// Root is where the tree lies, Base the commit the change is counted from, Changed the paths
	// that differ from it, deleted ones included.
	Root, Base string
	Changed    []string
	// Evidence is what is asked of the tests once the checks passed, nil for nothing. Before is
	// where the copy of the tree lies that a test is run in.
	Evidence *artifacts.Evidence
	Before   string
	// Scripts are those the project's scripts at any gate name: a change of one is named.
	Scripts []string
	// Stacks has Reel run its modules beyond go and the layers of extends; a run begun before Reel did
	// has it false.
	Stacks bool
	// Search gives the files of the tree with a line that matches a POSIX extended regular
	// expression, in letters of any case. It is asked before any command, and is nil for a run begun
	// before Reel passed a change that no check reads. Tell is handed each line of the plan before the
	// checks, nil for nobody. Search counts only with Stacks, and Tell only with Search.
	Search func(ctx context.Context, pattern string) ([]string, error)
	Tell   func(line string)
	// Access is what the commands of the checks reach beside the tree, "closed" or "open"; "" for a run
	// begun before a project said so, which is judged as then. AccessNote says why it is not what the
	// project asks for. ToCI says that somebody waits for CI before the work is merged, so that a check
	// the sandbox refused is left to it.
	Access, AccessNote string
	ToCI               bool
	// Seen are the names of the checks seen on the pull requests of the project.
	Seen []string
	// Place is "" for checks in the sandbox of this Mac and InContainer for checks in the container
	// named Container, where Root is the tree as the container has it. Nothing is left to CI then, a
	// project's own verify.sh is blocked and no test is run in a copy.
	Place, Container string
	// Main is the base commit's tree, nil for a run begun before Reel read covers and requires. It
	// counts only with Stacks.
	Main Tree
	// Proves has the tests of node, php and shell proven; a run begun before Reel did has it false.
	Proves bool
	// Compares has a red package of go tested again in a copy without the change, so that what was red there
	// already is not repaired; a run begun before Reel did has it false. It needs Before.
	Compares bool
	// Carried is what differs since Reel saw these checks pass on this tree, nil for nothing to carry.
	Carried *Carried
	// Clean clears a text that is quoted from a report of secrets and places of this machine; nil
	// leaves it.
	Clean func(string) string
	// Began is told of each command of the checks when it starts, with the folder of the tree cut out of
	// it, and nil for nobody. A question to a tool is no command of the checks.
	Began func(command string)
	// Now is the clock the time of each check is taken by, time.Now when nil.
	Now func() time.Time
}

// Tree is the files of the tree that is checked.
type Tree interface {
	// Files are its files as slash paths from the root; true marks a symbolic link.
	Files() map[string]bool
	Read(path string) ([]byte, error)
	// Shebang is the first line of a file when it begins with "#!", "" for any other.
	Shebang(path string) string
}

// Command is one command of a check, run in the root of the tree.
type Command struct {
	// Args starts with a program that is found on the PATH when it is no absolute path.
	Args []string
	// Env is added to the runner's environment, and each of Files is written where no check finds
	// it by itself, with its path in the variable it is named by.
	Env   []string
	Files map[string][]byte
	// Question asks a tool of the project something: its standard output is all that is wanted.
	Question bool
	// Without are paths that are put back to the base in a copy of the tree, in which the command
	// then runs; nil means the tree itself, an empty slice still the copy.
	Without []string
	// Untouched refuses that copy where it would differ from the base by more than the change: the run wrote
	// a file git does not know, or the tree is not as it was before the first check.
	Untouched bool
	// Keep are lines of the output that are all kept, however long it is.
	Keep *regexp.Regexp
	// Dirs are folders of files made as Files are, each with its path in the variable.
	Dirs map[string]map[string][]byte
	// Own says that the command has a limit of its own, Limit, and not the time of the checks; 0 is
	// no limit. Without Own, a Limit bounds the command within the time of the checks.
	Own   bool
	Limit time.Duration
	// See is called with every line of the output, however much of it is kept: cleaned of what may
	// not be named, with what the line as the command wrote it showed of a refusal and a busy port.
	// The line is not to be judged again: cleaning changes what a refusal is told by.
	See func(line []byte, refused, busy bool)
	// Report says that the command writes a report for programs to a file, whose path stands for
	// ReportFile in Args and Env.
	Report bool
}

// ReportFile stands for the path of a command's report.
const ReportFile = "{report}"

// Done is how a command ended.
type Done struct {
	// Code is the exit code, -1 when a signal ended the command or nothing says.
	Code   int
	Output []byte
	// Refused says that the whole output, not only what was kept, shows the sandbox saying no.
	Refused bool
	// Busy says that the whole output names a port that somebody else holds.
	Busy bool
	// Port says that the whole output shows a port of this Mac refused.
	Port bool
	// Late says that the time of the checks ran out, so that no further command is run.
	Late bool
	// Kept are the lines Keep asked for, Uncopied why the copy could not be made: nothing ran then.
	Kept     []byte
	Uncopied string
	// Report is what the command wrote into its report, nil for none that can be read. Over says
	// that its own Limit ended it, and not the time of the checks.
	Report []byte
	Over   bool
	// Unstarted says that nothing was run at all, the time of the checks being up.
	Unstarted bool
}

// Runner runs commands. An error ends the whole run of the checks: nothing is judged then.
type Runner interface {
	Run(ctx context.Context, c Command) (Done, error)
}

// told says what starts before it runs it.
type told struct {
	Runner
	began func(string)
	root  string
}

func (t told) Run(ctx context.Context, c Command) (Done, error) {
	if !c.Question {
		line := strings.Join(c.Args, " ")
		if t.root != "" {
			line = strings.ReplaceAll(strings.ReplaceAll(line, t.root+"/", ""), t.root, ".")
		}
		if len(c.Without) > 0 {
			line += ", without the change"
		}
		t.began(line)
	}
	return t.Runner.Run(ctx, c)
}

// ported notes whether a command of the checks did not pass and met a refused port of this Mac. A script of the
// project has the access it always had.
type ported struct {
	Runner
	refused *bool
}

func (p ported) Run(ctx context.Context, c Command) (Done, error) {
	done, err := p.Runner.Run(ctx, c)
	if !c.Own && !c.Question && done.Code != 0 && done.Port {
		*p.refused = true
	}
	return done, err
}

// all is the decision that no filter narrows.
const all = "ALL"

// checks is one run of the checks.
type checks struct {
	req   Request
	files map[string]bool
	tree  Tree
	run   Runner
	late  bool
	// explain says that the modules name what they would run and start nothing of it. toCI says that
	// the full set, where a narrowed run needs it, is left to CI.
	explain, toCI bool
	// asked are the answers of the shell that the plans share.
	asked map[string]Done
	// stack is nil for a run begun before Reel ran the layers and the modules beyond go.
	stack *stack
	// held are the covers of the run or of the plan.
	held []cover
	// mac names, by package, the tests built for macOS alone of what was left to CI.
	mac map[string]string
	// clock is the time of the commands that no line has yet.
	clock *meter
}

// Run runs the checks of every profile of the request.
func Run(ctx context.Context, req Request, tree Tree, runner Runner) (Report, error) {
	if req.Began != nil {
		// Around the runner, so that no way of starting a command goes untold.
		runner = told{runner, req.Began, req.Root}
	}
	port := false
	clock := newMeter(req.Now)
	runner = timed{ported{runner, &port}, clock}
	c := &checks{req: req, files: tree.Files(), tree: tree, run: runner, clock: clock}
	var report Report
	names := req.Profiles
	if req.Stacks {
		s, broken, err := c.stacked()
		if err != nil {
			return Report{}, err
		}
		// A stack or a layer that cannot work runs nothing.
		if len(broken) > 0 {
			names, report.results = nil, broken
		} else {
			c.stack, names = s, s.order
		}
	}
	c.toCI = req.FullRun == "ci"
	// Before any plan: a covered check is a skip in it.
	if c.stack != nil {
		var err error
		if report.notes, err = c.cover(); err != nil {
			return Report{}, err
		}
	}
	// Checks that passed on all but documents do not run again, and a change that no check reads runs
	// none, of which the layers have nothing to say.
	reused, tried, err := c.carry(ctx, names)
	if err != nil {
		return Report{}, err
	}
	var (
		unread *result
		whole  []*result
	)
	if !tried {
		if unread, whole, err = c.unread(ctx, names); err != nil {
			return Report{}, err
		}
	}
	switch {
	case reused != nil:
		report.results, names = []*result{reused}, nil
	case unread != nil:
		report.results, report.notes, names = []*result{unread}, nil, nil
	default:
		if err := c.announce(ctx, names, whole); err != nil {
			return Report{}, err
		}
	}
	results, notes, err := c.results(ctx, names)
	if err != nil {
		return Report{}, err
	}
	report.results, report.notes = append(report.results, results...), append(report.notes, notes...)
	report.late, report.contained = c.late, req.Place != ""
	if unread == nil && reused == nil && !c.late {
		c.ranNothing(&report)
	}
	report.judge()
	// A test proves something only of a change whose checks pass.
	if req.Evidence != nil && !c.late && report.Verdict == Passed {
		if err := c.evidence(ctx, &report); err != nil {
			return Report{}, err
		}
		report.judge()
	}
	if req.Stacks {
		report.saysWhatWasNotChecked()
	}
	// After the evidence, which leaves tests to CI too.
	if len(report.Left()) > 0 {
		report.notes = append(report.notes, artifacts.MacUnchecked)
	}
	if note := req.accessNote(); note != "" && unread == nil {
		report.notes = append(report.notes, note)
	}
	if note := c.macNote(); note != "" {
		report.notes = append(report.notes, note)
	}
	// Named only where something was left to CI: a row of the verification may rest on one of them.
	if names := artifacts.SeenChecks(req.Seen); names != "" && len(report.Left()) > 0 {
		report.notes = append(report.notes, artifacts.LeftAs(report.Left()), names)
	}
	// The setting is named only where changing it would help.
	if port && unread == nil && req.Access == "closed" && req.AccessNote == "" && req.Place == "" &&
		(len(report.Left()) > 0 || report.Verdict == Blocked) {
		report.notes = append(report.notes, artifacts.NeedsPort)
	}
	if req.FullRun == "ci" && unread == nil {
		of := "Reel ran only what changed since %.12s"
		if reused != nil {
			of = "What is carried is of what changed since %.12s alone"
		}
		report.notes = append(report.notes, fmt.Sprintf(of+"; the full set is left to CI (verify.full_run: ci).", req.Base))
	}
	if req.FullRun == "ci" && unread == nil && reused == nil && len(results) > 0 && report.Verdict == Passed && !report.passedAny() &&
		!slices.ContainsFunc(req.Changed, func(name string) bool { return !IsDocument(name) }) {
		report.notes = append(report.notes, artifacts.OnlyDocuments)
	}
	var rules []string
	for _, name := range req.Changed {
		if c.judges(name) {
			rules = append(rules, quoted(name))
		}
	}
	if len(rules) > 0 {
		report.notes = append(report.notes, "The change touches what decides the checks: "+strings.Join(rules, ", "))
	}
	return report, nil
}

// results runs the checks of each profile, or in a plan names them.
func (c *checks) results(ctx context.Context, names []string) (out []*result, notes []string, err error) {
	for _, name := range names {
		r := &result{profile: name, clock: c.clock.fresh()}
		// A profile that time left out is named: what did not run did not pass.
		if c.late {
			if name != "generic" && (c.stack == nil || !c.stack.pure(name)) {
				c.outOfTime(r, "checks")
				r.clock = nil
				out = append(out, r)
			}
			continue
		}
		err := c.profile(ctx, r)
		r.clock = nil
		if err != nil {
			return nil, nil, err
		}
		if note := c.allDropped(r); note != "" {
			notes = append(notes, note)
		}
		if len(r.lines) > 0 {
			out = append(out, r)
		}
	}
	return out, notes, nil
}

// judges says whether a change of the path changes what decides the checks.
func (c *checks) judges(name string) bool {
	return strings.HasPrefix(name, ".ai/profiles/") || strings.HasPrefix(name, ".ai/verify/") || name == ".ai/config.yaml" ||
		slices.ContainsFunc(c.req.Scripts, func(s string) bool { return path.Clean(s) == name }) || c.decides(name)
}

// question asks a tool of the project something.
func (c *checks) question(ctx context.Context, args ...string) (Done, error) {
	done, err := c.run.Run(ctx, Command{Args: args, Question: true})
	c.late = c.late || done.Late
	return done, err
}

// read is a file of the tree, "" for one it has not.
func (c *checks) read(name string) (string, error) {
	if _, ok := c.files[name]; !ok {
		return "", nil
	}
	content, err := c.tree.Read(name)
	return string(content), err
}

// decides says whether a changed file says which tools a module of the stack asks, and how.
func (c *checks) decides(name string) bool {
	return c.stack != nil && slices.ContainsFunc(c.stack.order, func(p string) bool { return matches(name, decidedBy[p]...) })
}

var decidedBy = map[string][]string{
	"node":   nodeConfig,
	"php":    slices.Concat([]string{"composer.json", "phpunit.xml*", "pint.json"}, phpstanConfig),
	"python": slices.Concat(pythonManifests, []string{"mypy.ini", ".mypy.ini", "ruff.toml", ".ruff.toml", "pytest.ini", "tox.ini"}),
	"ruby":   {"Gemfile", ".rubocop.yml", "*/.rubocop.yml", ".rubocop_todo.yml", ".rspec", "Rakefile", ".bundle/config"},
	"rust": {"Cargo.toml", "*/Cargo.toml", ".cargo/*", "rust-toolchain*", "rustfmt.toml", ".rustfmt.toml", "clippy.toml",
		".clippy.toml", "*/rustfmt.toml", "*/.rustfmt.toml", "*/clippy.toml", "*/.clippy.toml"},
	"shell": {runner, ".shellcheckrc", "*/.shellcheckrc"},
	"swift": {"Package.swift", "*/Package.swift", "Package@swift-*.swift", "*/Package@swift-*.swift", "Package.resolved", ".swift-version", ".swiftpm/*"},
}

// profile runs one profile: the project's verify.sh, a module of Reel's, or nothing.
func (c *checks) profile(ctx context.Context, r *result) error {
	dir := ".ai/profiles/" + r.profile
	p, err := c.installed(r.profile)
	if err != nil {
		return err
	}
	module := modules[r.profile]
	if c.stack == nil && r.profile != "go" {
		module = nil
	}
	switch {
	// Generic has no checks of its own: it covers nothing.
	case r.profile == "generic" && !p.script:
		return nil
	case !p.there && !p.linked:
		r.line("checks", "blocked", fmt.Sprintf("there is no %s in the tree, and the list of profiles is the base commit's", dir))
		return nil
	// A layer alone has no check of its own: its rows go to its bases.
	case c.stack != nil && c.stack.pure(r.profile):
		return nil
	case p.linked || c.stack == nil && p.get("extends") != "" || !p.script && module == nil:
		r.unknown = true
		r.skip("checks", "Reel does not run this profile yet; its checks are left to you")
		return nil
	}
	r.covers = p.get("verifies") != "nothing"
	rows, bad := c.table(r.profile, p)
	if bad != "" {
		r.line("profile.yaml", "fail", "profile.yaml:"+bad)
		return nil
	}
	var s *scope
	// A script is narrowed only when its profile says it can be.
	if c.req.FullRun == "ci" && (!p.script || slices.Contains(p.list("scope"), "changed")) {
		if len(c.req.Changed) == 0 {
			r.skip("checks", "scope: changed, no changed files")
			return nil
		}
		s = &scope{ci: c.toCI, files: c.req.Changed}
		if !p.script || slices.Contains(p.list("scope"), "map") {
			texts, broken, bad, err := c.maps(r.profile)
			if err != nil {
				return err
			}
			if bad != "" {
				r.line("map", "fail", "map "+broken+":"+bad)
				return nil
			}
			if len(texts) > 0 {
				s.text = strings.Join(texts, "\n")
				s.mapped = decide(s.text, c.req.Changed)
			}
		}
	}
	if p.script && c.req.Place != "" {
		r.line("verify.sh", "blocked", scriptNote)
		return nil
	}
	if !p.script {
		return module(c, ctx, r, rows, s)
	}
	if c.explain {
		return c.explainScript(ctx, r, p, rows, s, dir+"/verify.sh")
	}
	return c.script(ctx, r, p.profile, rows, s, dir+"/verify.sh")
}

// maps are the maps a narrowed run of the profile goes by, those of the layers whose tests run here first. bad is
// what is wrong with broken, the first that cannot be read as one, and "" where each can.
func (c *checks) maps(profile string) (texts []string, broken, bad string, err error) {
	for _, owner := range c.mapOwners(profile) {
		name := ".ai/verify/" + owner + ".map"
		text, err := c.read(name)
		if err != nil {
			return nil, "", "", err
		}
		if bad := checkMap(text); bad != "" {
			return nil, name, bad, nil
		}
		if _, ok := c.files[name]; ok {
			texts = append(texts, text)
		}
	}
	return texts, "", "", nil
}

// table is the table a profile is run by, with what the layers above it change.
func (c *checks) table(name string, p installed) ([]row, string) {
	if c.stack == nil {
		return p.table(nil, "")
	}
	rows, bad := c.stack.table(name)
	if bad != "" {
		return nil, bad
	}
	return c.stack.merged(name, rows), ""
}

// layerMaps are the layers alone whose tests are the profile's, the topmost first.
func (c *checks) layerMaps(name string) (out []string) {
	if c.stack == nil {
		return nil
	}
	for _, layer := range c.stack.order {
		if c.stack.pure(layer) && c.stack.owner("tests", c.stack.chain(layer)) == name {
			out = append(out, layer)
		}
	}
	return out
}

// allDropped is the note of a profile of whose checks the layers left none. In a full run that is
// no pass when nothing else passed.
func (c *checks) allDropped(r *result) string {
	if c.stack == nil || c.stack.pure(r.profile) || len(r.lines) == 0 {
		return ""
	}
	p := c.stack.of[r.profile]
	roles, changes := p.list("checks"), c.stack.changes(r.profile)
	var by []string
	for _, role := range roles {
		layer := dropper(changes, role)
		// A covered check runs in the profile that covers it.
		if layer == "" || c.coveredBy(r.profile, role) != "" {
			return ""
		}
		if !slices.Contains(by, layer) {
			by = append(by, layer)
		}
	}
	if len(roles) == 0 {
		return ""
	}
	r.dropped = true
	r.needsTool = r.needsTool || c.req.FullRun != "ci"
	return fmt.Sprintf("every check of %s was dropped by %s; nothing verified it", r.profile, strings.Join(by, ", "))
}

// scope is a run narrowed to the changed files.
type scope struct {
	ci    bool
	files []string
	// mapped are the map's decisions on the files, text the map itself; both empty without one.
	mapped []decision
	text   string
}

// selected is what the changed files reach: by the map, and by builtin where it has no line. Under
// ci an ALL beside filters is dropped, and note says so.
func (s *scope) selected(builtin func(string) []string) (filters []string, note string) {
	decisions := s.mapped
	if decisions == nil {
		for _, name := range s.files {
			decisions = append(decisions, decision{name, "?"})
		}
	}
	for _, d := range decisions {
		switch d.words {
		case "?":
			filters = append(filters, builtin(d.path)...)
		case "-":
		default:
			filters = append(filters, strings.Fields(d.words)...)
		}
	}
	slices.Sort(filters)
	filters = slices.Compact(filters)
	if !slices.Contains(filters, all) {
		return filters, ""
	}
	if rest := slices.DeleteFunc(slices.Clone(filters), func(f string) bool { return f == all }); s.ci && len(rest) > 0 {
		return rest, ", full set left to CI"
	}
	return []string{all}, ""
}

// scriptCommand is a project's verify.sh with the variables Jig hands it, in the tree at root.
func (c *checks) scriptCommand(root string, p profile, rows []row, s *scope, script string) Command {
	cmd := Command{
		Args:  []string{"bash", path.Join(root, script)},
		Env:   []string{"JIG_PROJECT=" + root, "JIG_AI_DIR=.ai"},
		Files: map[string][]byte{},
	}
	for name := range c.files {
		if strings.HasPrefix(name, ".ai/scripts/lib/") {
			cmd.Env = append(cmd.Env, "JIG_LIB="+path.Join(root, ".ai/scripts/lib"))
			break
		}
	}
	if len(rows) > 0 {
		cmd.Files["JIG_VERIFY_CHECKS"] = p.handed(rows)
	}
	if s != nil {
		full := c.req.FullRun
		// A plan narrowed for the proof leaves nothing to CI.
		if c.explain && !s.ci {
			full = "local"
		}
		cmd.Env = append(cmd.Env, "JIG_VERIFY_SCOPE=changed", "JIG_VERIFY_BASE="+c.req.Base, "JIG_VERIFY_FULL_RUN="+full)
		cmd.Files["JIG_VERIFY_FILES"] = []byte(strings.Join(s.files, "\n") + "\n")
		if s.mapped != nil {
			var everything []string
			for name := range c.files {
				if !strings.HasPrefix(name, "tests/") && !strings.HasPrefix(name, "docs/") && !strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, ".mdx") {
					everything = append(everything, name)
				}
			}
			slices.Sort(everything)
			cmd.Files["JIG_VERIFY_MAPPED"] = lines(s.mapped)
			cmd.Files["JIG_VERIFY_MAPPED_ALL"] = lines(decide(s.text, everything))
		}
	}
	return cmd
}

// script runs a project's verify.sh.
func (c *checks) script(ctx context.Context, r *result, p profile, rows []row, s *scope, script string) error {
	cmd := c.scriptCommand(c.req.Root, p, rows, s, script)
	cmd.Env = append(cmd.Env, c.coveredWords(r.profile)...)
	// A run begun before is judged by the whole output, as it was.
	var heard *scriptRun
	if c.refusable() {
		heard = &scriptRun{profile: r.profile}
		cmd.See = func(line []byte, refused, busy bool) { heard.see(line, refused, busy && c.portsOpen()) }
	}
	done, err := c.run.Run(ctx, cmd)
	if err != nil {
		return err
	}
	c.scripted(r, done, heard)
	return nil
}

func lines(decisions []decision) []byte {
	var out strings.Builder
	for _, d := range decisions {
		fmt.Fprintf(&out, "%s\t%s\n", d.path, d.words)
	}
	return []byte(out.String())
}

var verdictLine = regexp.MustCompile(`: (pass|fail|skip|incomplete)( \(.*\))?$`)
