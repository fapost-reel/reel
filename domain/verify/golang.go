package verify

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
)

// The go profile without a script of the project's, as Jig's module runs it (profiles/go.ts): go vet
// and go test, narrowed to the packages the changed files belong to and, for go test, those that
// import one of them.

const (
	vetLabel  = "static (go vet)"
	testLabel = "tests (go test)"
	moduleAll = "module-wide file changed, whole project"
)

// wholeModule are the files whose change reaches every package.
var wholeModule = []string{"go.mod", "go.sum", "go.work", "go.work.sum"}

// packageDir is the directory of the package a path belongs to: a testdata belongs to the one above.
func packageDir(name string) string {
	if i := strings.LastIndex(name, "/testdata/"); i >= 0 {
		return name[:i]
	}
	if strings.HasPrefix(name, "testdata/") {
		return "."
	}
	return path.Dir(name)
}

// pattern is a directory as go takes it on its command line.
func pattern(dir string) string {
	if dir == "." {
		return "."
	}
	return "./" + strings.TrimPrefix(dir, "./")
}

// affected is what a changed path reaches where the map has no line for it.
func affected(name string) []string {
	switch {
	case slices.Contains(wholeModule, name):
		return []string{all}
	case strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".rst") || strings.HasPrefix(name, "docs/") || strings.HasPrefix(name, ".ai/"):
		return nil
	}
	return []string{pattern(packageDir(name))}
}

// missing is the first package pattern with no .go file in its directory, such as a deleted package.
// A filter of a map may end in "/", by which the project asks for no importers.
func (c *checks) missing(patterns []string) string {
	for _, p := range patterns {
		has := false
		for name := range c.files {
			if base := path.Base(name); strings.HasSuffix(base, ".go") && !strings.HasPrefix(base, ".") && pattern(path.Dir(name)) == strings.TrimSuffix(p, "/") {
				has = true
				break
			}
		}
		if !has {
			return p
		}
	}
	return ""
}

// answer is how go list answered.
type answer int

const (
	answered answer = iota
	// failed is go list saying no, broken one that a signal or the limit ended: that says nothing.
	failed
	broken
)

// lines are those of the answer of a question.
func (c *checks) lines(ctx context.Context, args ...string) ([][]string, answer, error) {
	done, err := c.question(ctx, args...)
	switch {
	case err != nil || done.Late || done.Code < 0 || done.Code >= 128:
		return nil, broken, err
	case done.Code != 0 || len(done.Output) == 0:
		return nil, failed, nil
	}
	var out [][]string
	for line := range strings.SplitSeq(string(done.Output), "\n") {
		if words := strings.Fields(line); len(words) > 0 {
			out = append(out, words)
		}
	}
	return out, answered, nil
}

// withImporters adds every package that imports one of the given ones, directly or not: what go
// list calls Deps is all of them.
func (c *checks) withImporters(ctx context.Context, patterns []string) ([]string, answer, error) {
	imports, said, err := c.lines(ctx, "go", "list", "-f", "{{.ImportPath}} {{.Dir}}", "./...")
	if said != answered {
		return nil, said, err
	}
	deps, said, err := c.lines(ctx, "go", "list", "-f", `{{.Dir}} {{join .Deps " "}}`, "./...")
	if said != answered {
		return nil, said, err
	}
	listed := func(dir string) string {
		if dir == c.req.Root {
			return "."
		}
		return pattern(strings.TrimPrefix(dir, c.req.Root+"/"))
	}
	wanted := map[string]bool{}
	for _, words := range imports {
		if len(words) > 1 && slices.Contains(patterns, listed(words[1])) {
			wanted[words[0]] = true
		}
	}
	out := slices.Clone(patterns)
	for _, words := range deps {
		if slices.ContainsFunc(words[1:], func(d string) bool { return wanted[d] }) {
			out = append(out, listed(words[0]))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), answered, nil
}

// goModule runs the two checks of the go profile.
func (c *checks) goModule(ctx context.Context, r *result, rows []row, s *scope) error {
	found, err := c.question(ctx, "/bin/sh", "-c", `command -v "$1" >/dev/null 2>&1`, "sh", "go")
	if err != nil {
		return err
	}
	if c.late {
		c.outOfTime(r, vetLabel)
		return nil
	}
	if found.Code < 0 || found.Code >= 128 {
		r.line(vetLabel, "incomplete", "the search for go was killed")
		return nil
	}
	of := &module{checks: c, r: r, rows: rows}
	if found.Code != 0 {
		for _, check := range [][2]string{{"static", vetLabel}, {"tests", testLabel}} {
			// A run begun before Reel read covers says so of a dropped check too.
			if c.req.Main == nil || !of.dropped(check[0], check[1]) {
				r.lacking(check[1], "go not found in $PATH", notFound(found))
			}
		}
		return nil
	}
	// A plan asks no tool, so it names no version.
	version := ""
	if !c.explain {
		version = "unknown"
		if said, err := c.question(ctx, "go", "version"); err != nil {
			return err
		} else if line, _, _ := strings.Cut(strings.TrimSpace(string(said.Output)), "\n"); line != "" {
			version = line
		}
	}
	var selected []string
	note := ""
	if s != nil {
		selected, note = s.selected(affected)
	}

	for _, check := range []struct {
		role, label string
		importers   bool
	}{{"static", vetLabel, false}, {"tests", testLabel, true}} {
		if of.dropped(check.role, check.label) {
			continue
		}
		// run starts the check on the selected packages, the full set for none.
		run := func(why string, packages []string) error {
			if c.late {
				c.outOfTime(r, check.label)
				return nil
			}
			args, bad := command(rows, check.role, []string{"go"}, packages)
			if bad != "" {
				r.line(check.label, "fail", bad)
				return nil
			}
			if c.explain {
				if reason := strings.TrimPrefix(why, ", "); packages == nil && reason != "" {
					r.line(check.label, "full", reason)
				} else {
					r.would(check.label, packages)
				}
				return nil
			}
			cmd := Command{Args: args}
			var seen *goRun
			// The tests of go are judged by package: a fault is not to hide behind a refusal beside it.
			if check.role == "tests" && c.req.Access != "" {
				seen = &goRun{}
				cmd.See = seen.see
			}
			done, err := c.run.Run(ctx, cmd)
			if err != nil {
				return err
			}
			// Above that it did not end by itself.
			if seen != nil && !done.Late && done.Code > 0 && done.Code < 126 {
				if judged, err := seen.judge(ctx, c, r, cmd, check.label, why, done); judged || err != nil {
					return err
				}
			}
			c.judge(r, check.label, why, done)
			return nil
		}
		// wider is the full set where a narrowed run needs it, unless it is left to CI.
		wider := func(why, ran string) error {
			if s.ci {
				r.skip(check.label, fmt.Sprintf("scope: %s, full set left to CI", why))
				return nil
			}
			return run(version+", scope: "+ran, nil)
		}
		switch {
		case s == nil:
			err = run(version, nil)
		case len(selected) == 0:
			r.skip(check.label, "scope: no changed file maps to a package")
		case slices.Equal(selected, []string{all}):
			err = wider(moduleAll, moduleAll)
		// Who imports a package only go list tells.
		case c.explain && check.importers && c.missing(selected) == "":
			r.conditional(check.label, "go list for the importers", s)
		default:
			packages, said := selected, answered
			if check.importers && !c.explain {
				if packages, said, err = c.withImporters(ctx, selected); err != nil {
					return err
				}
			}
			// Vet runs on the changed packages alone, but is widened by the same missing one.
			switch gone := c.missing(packages); {
			case said == broken && c.late:
				c.outOfTime(r, check.label)
			case said == broken:
				r.line(check.label, "incomplete", "go list was killed")
			case said == failed:
				err = wider("go list failed", "go list failed, ran full set")
			case gone != "":
				why := fmt.Sprintf("package '%s' has no .go files", quoted(gone))
				err = wider(why, why+", ran full set")
			default:
				err = run(fmt.Sprintf("%s, scope: %d packages%s", version, len(packages), note), packages)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}
