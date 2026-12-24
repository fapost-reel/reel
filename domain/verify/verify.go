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
}

// Tree is the files of the tree that is checked.
type Tree interface {
	// Files are its files as slash paths from the root; true marks a symbolic link.
	Files() map[string]bool
	Read(path string) ([]byte, error)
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
	// Keep are lines of the output that are all kept, however long it is.
	Keep *regexp.Regexp
	// Dirs are folders of files made as Files are, each with its path in the variable.
	Dirs map[string]map[string][]byte
	// Own says that the command has a limit of its own, Limit, and not the time of the checks; 0 is
	// no limit.
	Own   bool
	Limit time.Duration
}

// Done is how a command ended.
type Done struct {
	// Code is the exit code, -1 when a signal ended the command or nothing says.
	Code   int
	Output []byte
	// Refused says that the whole output, not only what was kept, shows the sandbox saying no.
	Refused bool
	// Late says that the time of the checks ran out, so that no further command is run.
	Late bool
	// Kept are the lines Keep asked for, Uncopied why the copy could not be made: nothing ran then.
	Kept     []byte
	Uncopied string
}

// Runner runs commands. An error ends the whole run of the checks: nothing is judged then.
type Runner interface {
	Run(ctx context.Context, c Command) (Done, error)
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
}

// Run runs the checks of every profile of the request.
func Run(ctx context.Context, req Request, tree Tree, runner Runner) (Report, error) {
	c := &checks{req: req, files: tree.Files(), tree: tree, run: runner}
	var report Report
	for _, name := range req.Profiles {
		r := &result{profile: name}
		// A profile that time left out is named: what did not run did not pass.
		if c.late {
			if name != "generic" {
				c.outOfTime(r, "checks")
				report.results = append(report.results, r)
			}
			continue
		}
		if err := c.profile(ctx, r); err != nil {
			return Report{}, err
		}
		if len(r.lines) > 0 {
			report.results = append(report.results, r)
		}
	}
	report.late = c.late
	report.judge()
	// A test proves something only of a change whose checks pass.
	if req.Evidence != nil && !c.late && report.Verdict == Passed {
		if err := c.evidence(ctx, &report); err != nil {
			return Report{}, err
		}
		report.judge()
	}
	if req.FullRun == "ci" {
		report.notes = append(report.notes, fmt.Sprintf("Reel ran only what changed since %.12s; the full set is left to CI (verify.full_run: ci).", req.Base))
	}
	var rules []string
	for _, name := range req.Changed {
		if strings.HasPrefix(name, ".ai/profiles/") || strings.HasPrefix(name, ".ai/verify/") || name == ".ai/config.yaml" ||
			slices.ContainsFunc(req.Scripts, func(s string) bool { return path.Clean(s) == name }) {
			rules = append(rules, name)
		}
	}
	if len(rules) > 0 {
		report.notes = append(report.notes, "The change touches what decides the checks: "+strings.Join(rules, ", "))
	}
	return report, nil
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

// profile runs one profile: the project's verify.sh, the module of go, or nothing.
func (c *checks) profile(ctx context.Context, r *result) error {
	dir := ".ai/profiles/" + r.profile
	script, has := dir+"/verify.sh", false
	linked := c.files[".ai"] || c.files[".ai/profiles"] || c.files[dir] || c.files[dir+"/profile.yaml"]
	for name := range c.files {
		has = has || strings.HasPrefix(name, dir+"/")
	}
	text, err := c.read(dir + "/profile.yaml")
	if err != nil {
		return err
	}
	p := profile{text}
	_, scripted := c.files[script]
	switch {
	// Generic has no checks of its own: it covers nothing.
	case r.profile == "generic" && !scripted:
		return nil
	case !has && !linked:
		r.line("checks", "blocked", fmt.Sprintf("there is no %s in the tree, and the list of profiles is the base commit's", dir))
		return nil
	case linked || p.get("extends") != "" || !scripted && r.profile != "go":
		r.skip("checks", "Reel does not run this profile yet; its checks are left to you")
		return nil
	}
	r.covers = p.get("verifies") != "nothing"
	rows, bad := p.table()
	if bad != "" {
		r.line("profile.yaml", "fail", "profile.yaml:"+bad)
		return nil
	}
	var s *scope
	// A script is narrowed only when its profile says it can be.
	if c.req.FullRun == "ci" && (!scripted || slices.Contains(p.list("scope"), "changed")) {
		if len(c.req.Changed) == 0 {
			r.skip("checks", "scope: changed, no changed files")
			return nil
		}
		s = &scope{ci: true, files: c.req.Changed}
		if !scripted || slices.Contains(p.list("scope"), "map") {
			name := ".ai/verify/" + r.profile + ".map"
			text, err := c.read(name)
			if err != nil {
				return err
			}
			if bad := checkMap(text); bad != "" {
				r.line("map", "fail", "map "+name+":"+bad)
				return nil
			}
			if _, ok := c.files[name]; ok {
				s.text, s.mapped = text, decide(text, c.req.Changed)
			}
		}
	}
	if !scripted {
		return c.goModule(ctx, r, rows, s)
	}
	return c.script(ctx, r, p, rows, s, script)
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
		cmd.Env = append(cmd.Env, "JIG_VERIFY_SCOPE=changed", "JIG_VERIFY_BASE="+c.req.Base, "JIG_VERIFY_FULL_RUN="+c.req.FullRun)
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
	done, err := c.run.Run(ctx, c.scriptCommand(c.req.Root, p, rows, s, script))
	if err != nil {
		return err
	}
	c.scripted(r, done)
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
