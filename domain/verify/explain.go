package verify

// The plan of a run: what the checks would do, told without starting a tool. The modules select as in
// a run; where one would start a tool it names the check and its state, as Jig's --explain does: full,
// filtered, conditional or skip, and blocked or fail for a check that would end so at once.

import (
	"context"
	"regexp"
	"slices"
	"strings"
)

const (
	explainEnv = "JIG_VERIFY_EXPLAIN=1"
	wholeSet   = "the full set"
)

// planRunner starts nothing of a project's checks: it lets through the questions of the shell, each
// once, and a script asked to explain. Anything else ends as a command that was killed, which leaves
// the plan incomplete.
type planRunner struct {
	run   Runner
	asked map[string]Done
}

func (p planRunner) Run(ctx context.Context, c Command) (Done, error) {
	switch {
	case c.Question && len(c.Args) > 0 && c.Args[0] == "/bin/sh":
		key := strings.Join(c.Args, "\x00")
		if done, ok := p.asked[key]; ok {
			return done, nil
		}
		done, err := p.run.Run(ctx, c)
		if err == nil && !done.Late && done.Code >= 0 && done.Code < 128 {
			p.asked[key] = done
		}
		return done, err
	case slices.Contains(c.Env, explainEnv):
		return p.run.Run(ctx, c)
	}
	return Done{Code: -1}, nil
}

// plan is what the checks of the profiles would do: narrowed to the change or of the full set. toCI
// says that the full set, where a narrowed run needs it, is left to CI.
func (c *checks) plan(ctx context.Context, names []string, narrowed, toCI bool) ([]*result, error) {
	if c.asked == nil {
		c.asked = map[string]Done{}
	}
	p := *c
	p.explain, p.toCI, p.run = true, toCI, planRunner{c.run, c.asked}
	p.req.FullRun = "local"
	if narrowed {
		p.req.FullRun = "ci"
	}
	// A plan narrows otherwise, so a map may hold a cover back in one and not in the other.
	if p.stack != nil {
		if _, err := p.cover(); err != nil {
			return nil, err
		}
	}
	results, _, err := p.results(ctx, names)
	return results, err
}

func (c *checks) tell(line string) {
	if c.req.Tell != nil {
		c.req.Tell("plan: " + line)
	}
}

// announce tells the plan of the run as it will be. whole is the plan of the full set, when one was
// made already. A run begun before Reel told one has nobody to search for.
func (c *checks) announce(ctx context.Context, names []string, whole []*result) error {
	if c.stack == nil || c.req.Search == nil || c.req.Tell == nil {
		return nil
	}
	if c.toCI || whole == nil {
		var err error
		if whole, err = c.plan(ctx, names, c.toCI, c.toCI); err != nil {
			return err
		}
	}
	for _, line := range (Report{results: whole}).Lines() {
		c.tell(line)
	}
	return nil
}

// would is the line of a plan for a check that would start, on the full set for no selection.
func (r *result) would(check string, selected []string) {
	if selected == nil {
		r.line(check, "full", wholeSet)
		return
	}
	r.line(check, "filtered", clip(strings.Join(selected, " ")))
}

// conditional is the line of a plan for a check whose selection only a tool of the project can tell.
func (r *result) conditional(check, what string, s *scope) {
	why := "needs " + what
	if s != nil && !s.ci {
		why += "; full set possible"
	}
	r.line(check, "conditional", why)
}

// explainScript asks a project's verify.sh what it would run. Only an answer of plan lines alone
// counts: anything else leaves the plan unknown.
func (c *checks) explainScript(ctx context.Context, r *result, p installed, rows []row, s *scope, script string) error {
	unknown := func(why string) {
		r.unknown = true
		r.line("plan", "unknown", why)
	}
	if scopes := p.list("scope"); !slices.Contains(scopes, "changed") || !slices.Contains(scopes, "explain") {
		unknown("it does not declare explain")
		return nil
	}
	cmd := c.scriptCommand(c.req.Root, p.profile, rows, s, script)
	cmd.Env, cmd.Question = append(append(cmd.Env, c.coveredWords(r.profile)...), explainEnv), true
	done, err := c.run.Run(ctx, cmd)
	switch {
	case err != nil:
		return err
	case done.Late:
		c.late = true
		unknown("out of time")
		return nil
	case done.Code != 0:
		unknown("verify.sh failed to explain")
		return nil
	}
	// The check may hold ": " and parentheses: the state is the last one.
	shape := regexp.MustCompile(`^PLAN ` + regexp.QuoteMeta(r.profile) + `: (.*): (full|filtered|skip|conditional) \((.*)\)$`)
	var found [][]string
	for text := range strings.SplitSeq(string(done.Output), "\n") {
		if text = strings.TrimRight(text, "\r"); text == "" {
			continue
		}
		m := shape.FindStringSubmatch(text)
		if m == nil {
			unknown("verify.sh answered more than a plan")
			return nil
		}
		found = append(found, m)
	}
	if len(found) == 0 {
		unknown("verify.sh named no check")
	}
	for _, m := range found {
		r.line(m[1], m[2], m[3])
	}
	return nil
}
