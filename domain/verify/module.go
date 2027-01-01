package verify

// What the modules of Jig's profiles share (scripts/lib/profile.sh): their questions of the tree and
// its tools, a check by the profile's table and what a narrowed run selects.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// modules are the profiles Reel runs without a script of the project's.
var modules = map[string]func(*checks, context.Context, *result, []row, *scope) error{
	"go": (*checks).goModule, "node": (*checks).nodeModule, "php": (*checks).phpModule, "python": (*checks).pythonModule,
	"ruby": (*checks).rubyModule, "rust": (*checks).rustModule, "shell": (*checks).shellModule, "swift": (*checks).swiftModule,
}

const (
	haveScript  = `command -v "$1" >/dev/null 2>&1`
	thereScript = `for p; do if [ -d "$p" ]; then echo "d $p"; elif [ -f "$p" ] && [ -x "$p" ]; then echo "x $p"; elif [ -e "$p" ]; then echo "f $p"; fi; done`
)

var (
	// docFiles are read by no test.
	docFiles = []string{"*.md", "*.rst", "docs/*", ".ai/*"}
	// assetFiles are how the front end is built, whose result a browser test loads.
	assetFiles = []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb",
		"vite.config.*", "webpack.config.*", "rollup.config.*", "tailwind.config.*", "postcss.config.*"}
	// sourceFiles of a front end are neither built nor served by a test run of another language.
	sourceFiles = []string{"*.vue", "*.svelte", "*.js", "*.mjs", "*.cjs", "*.jsx", "*.ts", "*.mts", "*.cts", "*.tsx", "*.css", "*.scss",
		"*.sass", "*.less", "*.styl"}
)

// module is one run of such a profile. An error stops it: nothing is run or asked after it.
type module struct {
	*checks
	ctx  context.Context
	r    *result
	rows []row
	// s is nil for the full set.
	s   *scope
	err error
	// unasked says that a plan did not put the last question, which only a tool could answer.
	unasked bool
	// env is added to every command. unmet says why a check that would start cannot; cause why a
	// failed one is not the change's to mend, from the lines keep asks for.
	env   []string
	unmet string
	cause func(output string) string
	keep  *regexp.Regexp
	// dirs are variables that every command gets with a folder of its own, empty but for what the module
	// gives it in given. judged gives the verdict of a command that ended where the module reads it itself.
	dirs   []string
	given  map[string]map[string][]byte
	judged func(label, note string, done Done) bool
	// wrap puts a module's own words before those of a check, after the plan is told; nil leaves them as they are.
	wrap func(args []string) []string
}

// manifest is what a module reads of the project. A link is not followed in a snapshot, so what
// hangs on it cannot be judged: ok is false and the profile has its line.
func (c *checks) manifest(r *result, name string) (text string, ok bool, err error) {
	if c.files[name] {
		r.line("checks", "blocked", name+" is a link, which is not read")
		return "", false, nil
	}
	text, err = c.read(name)
	return text, err == nil, err
}

// command is one of the module's. Its home folder is an empty one: the person's is closed to it,
// and pnpm, yarn and composer break on that.
func (m *module) command(args []string) Command {
	dirs := map[string]map[string][]byte{"HOME": {}}
	for _, name := range m.dirs {
		files := map[string][]byte{}
		for file, content := range m.given[name] {
			files[file] = slices.Clone(content)
		}
		dirs[name] = files
	}
	return Command{Args: args, Env: m.env, Keep: m.keep, Dirs: dirs}
}

// ask puts a question; ok is false when nothing was learnt, the command killed or late.
func (m *module) ask(args ...string) (Done, bool) {
	if m.err != nil || m.late {
		return Done{}, false
	}
	// A plan starts no tool.
	if m.unasked = m.explain && args[0] != "/bin/sh"; m.unasked {
		return Done{}, false
	}
	cmd := m.command(args)
	cmd.Question = true
	done, err := m.run.Run(m.ctx, cmd)
	m.err, m.late = err, m.late || done.Late
	return done, err == nil && !done.Late && done.Code >= 0 && done.Code < 128
}

// unanswered is the line of a check whose question was not answered.
func (m *module) unanswered(check, what string) {
	if m.late {
		m.outOfTime(m.r, check)
		return
	}
	if m.unasked {
		m.r.conditional(check, what, m.s)
		return
	}
	m.r.line(check, "incomplete", what+" was killed")
}

// found says whether a program is on the path; ok is false when that was not learnt.
func (m *module) found(check, tool string) (found, ok bool) {
	done, ok := m.search(check, tool)
	return done.Code == 0, ok
}

// search is how the search for a program ended.
func (m *module) search(check, tool string) (Done, bool) {
	done, ok := m.ask("/bin/sh", "-c", haveScript, "sh", tool)
	if !ok {
		m.unanswered(check, "the search for "+tool)
	}
	return done, ok
}

// there says what of the paths the sandbox finds, what git ignores among them: "d", "f", or "x" for
// a file that can be run.
func (m *module) there(paths ...string) (map[string]string, bool) {
	done, ok := m.ask(append([]string{"/bin/sh", "-c", thereScript, "sh"}, paths...)...)
	if !ok {
		m.unanswered("checks", "the question which files are there")
		return nil, false
	}
	out := map[string]string{}
	for line := range strings.SplitSeq(string(done.Output), "\n") {
		if kind, path, ok := strings.Cut(line, " "); ok {
			out[path] = kind
		}
	}
	return out, true
}

// required are the packages a manifest asks for in the blocks, none for one that is no JSON: its
// manager says what is wrong with it.
func required(manifest string, blocks ...string) map[string]bool {
	var read map[string]json.RawMessage
	_ = json.Unmarshal([]byte(manifest), &read)
	out := map[string]bool{}
	for _, block := range blocks {
		var packages map[string]any
		_ = json.Unmarshal(read[block], &packages)
		for name := range packages {
			out[name] = true
		}
	}
	return out
}

// version is the first line a tool prints of itself.
func (m *module) version(args ...string) string {
	if m.explain {
		return ""
	}
	done, _ := m.ask(args...)
	return firstLine(done.Output)
}

// firstLine is the first line of what a tool said of itself. A line that names a place of this machine
// is a warning, which PHP writes there too.
func firstLine(output []byte) string {
	for line := range strings.SplitSeq(string(output), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "/") && !strings.Contains(line, " /") && !strings.Contains(line, " phar:") {
			return line
		}
	}
	return "unknown"
}

// dropped says that the check is not the module's to run, with its line: another profile covers it,
// or a layer dropped it.
func (m *module) dropped(role, label string) bool {
	if by := m.coveredBy(m.r.profile, role); by != "" {
		m.r.skip(label, fmt.Sprintf("scope: covered by %s, %s:%s", by, m.r.profile, role))
		return true
	}
	for _, r := range m.rows {
		if r.role == role && r.field == "drop" {
			m.r.skip(label, fmt.Sprintf("scope: dropped by %s, %s:%s", r.value, m.r.profile, role))
			return true
		}
	}
	return false
}

// lacking is a check skipped for want of a program: with nothing else passed that is no pass. gone says that
// the search found none (notFound).
func (m *module) lacking(check, why string, gone bool) {
	m.r.lacking(check, why, gone)
}

// absent is a check the project does not have. A profile with nothing but such ones checks nothing,
// which is no pass; beside a check that the scope skips it is no gap.
func (m *module) absent(check, why string) {
	m.r.skip(check, why)
	code := func(name string) bool { return !matches(name, nodeDocs...) && !matches(name, docFiles...) }
	m.r.empty, m.r.documents = true, m.s != nil && !slices.ContainsFunc(m.req.Changed, code)
}

// wide is a check that needs the full set, which a narrowed run leaves to CI.
func (m *module) wide(check, why string) {
	// A plan that leaves nothing to CI names the full set.
	if m.explain && !m.s.ci {
		m.r.line(check, "full", why)
		return
	}
	m.r.skip(check, "scope: "+why+", full set left to CI")
}

// narrowed runs the tests that the changed files reach, or says why the full set is left to CI.
func (m *module) narrowed(label, version string, reaches func(string) []string, why func(string) string, run func(note string, filters []string)) {
	filters, note := m.s.selected(reaches)
	gone := m.missingFile(filters)
	switch {
	case len(filters) == 0:
		m.r.skip(label, "scope: no changed file maps to a test")
	case slices.Equal(filters, []string{all}):
		m.wide(label, why(m.s.cause(reaches)))
	case gone != "":
		m.wide(label, fmt.Sprintf("filter '%s' selects no tests", quoted(gone)))
	default:
		run(fmt.Sprintf("%s, scope: %d test files%s", version, len(filters), note), arguments(filters))
	}
}

// whyAll says why a changed path asks for every test of a profile whose sources end in extension,
// assets the files of its front end's build and wide those that reach any test.
func whyAll(name, extension string, assets, wide []string) string {
	switch {
	case name == "":
		return "not narrowable"
	case matches(name, assets...):
		return quoted(name) + " changes the asset build, which browser tests load"
	case matches(name, wide...):
		return quoted(name) + " can affect any test"
	case strings.HasSuffix(name, extension):
		return "no test is named after " + quoted(name)
	}
	return "the profile cannot map " + quoted(name) + " to tests"
}

// Reads says whether a module reads the text of a file of the tree.
func Reads(name string) bool {
	return pythonReads(name) || name == "Gemfile.lock" || cargoManifest(name)
}

// check runs a check of the table: the full set for no selection. after are words the table cannot
// hold, which follow its own.
func (m *module) check(role, label, note string, standard, selected []string, after ...string) {
	args, why := command(m.rows, role, standard, selected)
	args = append(args, after...)
	switch {
	case why != "":
		m.r.line(label, "fail", why)
	case m.unmet != "":
		m.r.line(label, "blocked", m.unmet)
	case m.late:
		m.outOfTime(m.r, label)
	case m.explain:
		m.r.would(label, selected)
	case m.err == nil:
		if m.wrap != nil {
			args = m.wrap(args)
		}
		done, err := m.run.Run(m.ctx, m.command(args))
		if m.err = err; err != nil {
			return
		}
		if m.judged != nil && !done.Late && m.judged(label, note, done) {
			return
		}
		if m.cause != nil && !done.Late && done.Code > 0 && done.Code < 126 && !done.Refused {
			if why := m.cause(string(done.Output) + "\n" + string(done.Kept)); why != "" {
				m.r.output = append(m.r.output, done.Output...)
				m.r.line(label, "blocked", why)
				return
			}
		}
		m.judge(m.r, label, note, done)
	}
}

// argument keeps a name of the project from being taken for an option.
func argument(name string) string {
	if strings.HasPrefix(name, "-") {
		return "./" + name
	}
	return name
}

func arguments(names []string) (out []string) {
	for _, name := range names {
		out = append(out, argument(name))
	}
	return out
}

// has says whether the tree has a file or a folder of the name.
func (c *checks) has(name string) bool {
	if _, ok := c.files[name]; ok {
		return true
	}
	for file := range c.files {
		if strings.HasPrefix(file, name+"/") {
			return true
		}
	}
	return false
}

// missingFile is the first filter that names nothing in the tree, "" for none.
func (c *checks) missingFile(filters []string) string {
	if i := slices.IndexFunc(filters, func(f string) bool { return !c.has(f) }); i >= 0 {
		return filters[i]
	}
	return ""
}

// changedFiles are the changed files that are still there, of one of the extensions.
func (c *checks) changedFiles(extensions ...string) (out []string) {
	for _, name := range c.req.Changed {
		if _, ok := c.files[name]; ok && slices.ContainsFunc(extensions, func(e string) bool { return strings.HasSuffix(name, e) }) {
			out = append(out, name)
		}
	}
	return out
}

// matches says whether a path matches one of the globs, whose * crosses a /.
func matches(path string, globs ...string) bool {
	return slices.ContainsFunc(globs, func(g string) bool { return fnmatch(g, path) })
}

func (c *checks) changedAny(globs ...string) bool {
	return slices.ContainsFunc(c.req.Changed, func(name string) bool { return matches(name, globs...) })
}

// cause is the first changed path whose own rule asks for the full set, "" when the project's map did.
func (s *scope) cause(builtin func(string) []string) string {
	if s.mapped != nil {
		for _, d := range s.mapped {
			if d.words == "?" && slices.Contains(builtin(d.path), all) {
				return d.path
			}
		}
		return ""
	}
	if i := slices.IndexFunc(s.files, func(f string) bool { return slices.Contains(builtin(f), all) }); i >= 0 {
		return s.files[i]
	}
	return ""
}
