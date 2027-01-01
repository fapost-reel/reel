package verify

// The shell profile without a script of the project's, as Jig's module runs it (profiles/shell.ts):
// shellcheck over each script and the project's tests/run.sh. A script with no test named after it
// asks for the full set, unless the functions the change edited tell who calls them (shellcalls.go).

import (
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	lintLabel  = "lint (shellcheck)"
	suiteLabel = "tests (tests/run.sh)"
	runner     = "tests/run.sh"
)

var testName = regexp.MustCompile(`(?m)^[ \t]*(?:function[ \t]+(test_\w*)[ \t]*(?:\{.*)?\r?$|(?:function[ \t]+)?(test_\w*)[ \t]*\(\))`)

// scripts are the shell scripts of the tree: by their name, or by their first line.
func (c *checks) scripts() (out []string) {
	for _, name := range slices.Sorted(maps.Keys(c.files)) {
		head := c.tree.Shebang(name)
		if !c.files[name] && (strings.HasSuffix(name, ".sh") ||
			strings.HasPrefix(head, "#!") && (strings.Contains(head, "bash") || strings.HasSuffix(head, "/sh") || strings.HasSuffix(head, "env sh"))) {
			out = append(out, name)
		}
	}
	return out
}

// shellTests are the filters of tests/run.sh that a changed path asks for.
func (c *checks) shellTests(name string) []string {
	switch {
	case matches(name, "*.md", "docs/*", ".ai/knowledge/*", ".ai/workspace/*", ".ai/specs/*") || path.Base(name) == ".shellcheckrc":
		return nil
	case name == runner || strings.HasPrefix(name, "tests/lib/"):
	case strings.HasPrefix(name, "tests/") && strings.HasSuffix(name, ".t.sh"):
		return []string{strings.TrimSuffix(strings.TrimPrefix(name, "tests/"), ".t.sh") + "::"}
	case strings.HasSuffix(name, ".sh"):
		base := strings.TrimSuffix(path.Base(name), ".sh")
		if _, ok := c.files["tests/"+base+".t.sh"]; ok {
			return []string{base + "::"}
		}
	}
	return []string{all}
}

// testNames are the tests tests/run.sh would find, one to a line, read and never sourced.
func (c *checks) testNames() (string, error) {
	var out strings.Builder
	for file, link := range c.files {
		base, ok := strings.CutSuffix(strings.TrimPrefix(file, "tests/"), ".t.sh")
		if !ok || link || !strings.HasPrefix(file, "tests/") || strings.HasPrefix(base, ".") || strings.Contains(base, "/") {
			continue
		}
		text, err := c.read(file)
		if err != nil {
			return "", err
		}
		for _, m := range testName.FindAllStringSubmatch(text, -1) {
			out.WriteString(base + "::" + m[1] + m[2] + "\n")
		}
	}
	return out.String(), nil
}

// ranked orders how the commands of one check ended, the one that says the most first: a check has
// one line, whatever the number of its commands.
func ranked(order ...func(Done) bool) func(Done) int {
	return func(d Done) int {
		if i := slices.IndexFunc(order, func(is func(Done) bool) bool { return is(d) }); i >= 0 {
			return len(order) - i
		}
		return 0
	}
}

var (
	wasLate    = func(d Done) bool { return d.Late }
	wasKilled  = func(d Done) bool { return d.Code < 0 || d.Code >= 128 }
	hasFailed  = func(d Done) bool { return d.Code > 0 && d.Code < 126 && !d.Refused }
	wasRefused = func(d Done) bool { return d.Code != 0 && d.Refused }
	notStarted = func(d Done) bool { return d.Code != 0 }
)

// each starts the check once on each selection and gives how the worst of them ended, with what all
// wrote. ok is false when the check has its line already.
func (m *module) each(role, label string, standard []string, selections []string, rank func(Done) int, shape func(*Command)) (worst Done, ok bool) {
	var output []byte
	for _, selection := range selections {
		args, why := command(m.rows, role, standard, []string{selection})
		if why != "" {
			m.r.line(label, "fail", why)
			return worst, false
		}
		if m.late {
			worst.Late = true
			break
		}
		if m.explain {
			// One line for the check, whatever the number of its commands.
			planned := selections
			if m.s == nil {
				planned = nil
			}
			m.r.would(label, planned)
			return worst, false
		}
		cmd := m.command(args)
		if shape != nil {
			shape(&cmd)
		}
		done, err := m.run.Run(m.ctx, cmd)
		if m.err = err; err != nil {
			return worst, false
		}
		output = append(output, done.Output...)
		m.late = m.late || done.Late
		if rank(done) > rank(worst) {
			worst = done
		}
	}
	worst.Output = output
	return worst, true
}

func (c *checks) shellModule(ctx context.Context, r *result, rows []row, s *scope) error {
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s}
	there, ok := m.there(runner)
	if !ok {
		return m.err
	}
	if !m.dropped("lint", lintLabel) {
		m.lint()
	}
	if m.err != nil || m.dropped("tests", suiteLabel) {
		return m.err
	}
	if there[runner] != "x" {
		m.absent(suiteLabel, "not found or not executable")
		return m.err
	}
	return m.suite()
}

func (m *module) lint() {
	list, wide := m.scripts(), false
	if m.s != nil {
		wide = slices.ContainsFunc(m.req.Changed, func(f string) bool { return path.Base(f) == ".shellcheckrc" })
		list = slices.DeleteFunc(list, func(f string) bool { return !slices.Contains(m.req.Changed, f) })
	}
	switch {
	case wide:
		m.wide(lintLabel, ".shellcheckrc changed; whole script set")
		return
	case len(list) == 0 && m.s != nil:
		m.r.skip(lintLabel, "scope: no changed shell scripts")
		return
	case len(list) == 0:
		m.absent(lintLabel, "no shell scripts found")
		return
	}
	found, ok := m.search(lintLabel, "shellcheck")
	switch {
	case !ok:
		return
	case found.Code != 0:
		m.lacking(lintLabel, "shellcheck not found", notFound(found))
		return
	}
	version := "unknown"
	// Every verdict names it: rules move between releases. A plan gives none.
	if !m.explain {
		said, ok := m.ask("shellcheck", "--version")
		if !ok {
			m.unanswered(lintLabel, "shellcheck --version")
			return
		}
		for line := range strings.SplitSeq(string(said.Output), "\n") {
			if v, ok := strings.CutPrefix(line, "version: "); ok {
				version = v
				break
			}
		}
	}
	note := "shellcheck " + version
	if m.s != nil {
		note += fmt.Sprintf(", scope: %d files", len(list))
	}
	rank := ranked(wasLate, hasFailed, wasKilled, wasRefused, notStarted)
	if worst, ok := m.each("lint", lintLabel, []string{"shellcheck"}, arguments(list), rank, nil); ok {
		m.judge(m.r, lintLabel, note, worst)
	}
}

func (m *module) suite() error {
	// verdict reads an exit code of tests/run.sh: 3 is its word that a test did not finish.
	verdict := func(done Done, note string) {
		why := ""
		switch {
		case done.Late:
		case done.Code == 3:
			why = "a test did not finish"
		case done.Code < 0:
			why = "killed by a signal"
		case done.Code >= 128:
			why = fmt.Sprintf("killed by signal %d", done.Code-128)
		}
		if why == "" {
			m.judge(m.r, suiteLabel, note, done)
			return
		}
		if note != "" {
			why += ", " + note
		}
		m.r.output = append(m.r.output, done.Output...)
		m.r.line(suiteLabel, "incomplete", why)
	}
	if m.s == nil {
		args, why := command(m.rows, "tests", []string{runner}, nil)
		switch {
		case why != "":
			m.r.line(suiteLabel, "fail", why)
		case m.late:
			m.outOfTime(m.r, suiteLabel)
		case m.explain:
			m.r.would(suiteLabel, nil)
		default:
			done, err := m.run.Run(m.ctx, m.command(args))
			if err != nil {
				return err
			}
			verdict(done, "")
		}
		return nil
	}
	filters, left := m.s.selected(m.shellReaches(m.s))
	// A filter goes to the runner as an option would.
	if slices.ContainsFunc(filters, func(f string) bool { return strings.HasPrefix(f, "-") }) {
		filters = []string{all}
	}
	why := "not narrowable"
	if !slices.Contains(filters, all) {
		names, err := m.testNames()
		if err != nil {
			return err
		}
		// The runner answers a filter that selects no test with a failure.
		if i := slices.IndexFunc(filters, func(f string) bool { return !strings.Contains(names, f) }); i >= 0 {
			why, filters = fmt.Sprintf("filter '%s' selects no tests", quoted(filters[i])), []string{all}
		}
	}
	switch {
	case slices.Contains(filters, all):
		m.wide(suiteLabel, why)
	case len(filters) == 0:
		m.r.skip(suiteLabel, "scope: no changed file maps to a test")
	default:
		rank := ranked(wasLate, wasKilled, func(d Done) bool { return d.Code == 3 }, hasFailed, wasRefused, notStarted)
		worst, ok := m.each("tests", suiteLabel, []string{runner}, filters, rank, func(cmd *Command) {
			cmd.Env = []string{"JIG_VERIFY_SCOPE=changed"}
			cmd.Files = map[string][]byte{"JIG_VERIFY_FILES": []byte(strings.Join(m.req.Changed, "\n") + "\n")}
		})
		if ok {
			verdict(worst, fmt.Sprintf("scope: %d filters%s", len(filters), left))
		}
	}
	return m.err
}
