package verify

// The carry and lock of Jig's profiles, as Jig collects them for a new tree (core/task/bootstrap).

import (
	"slices"

	"github.com/fapost-reel/reel/domain/settings"
)

// Derived is what the profiles ask a run's tree to be given: the lists of the whole stack, or of the
// named profiles when no stack can be built. A layer whose table of checks is wrong keeps its lists,
// and a profile that is a link is not read.
func Derived(profiles []string, tree Tree) (settings.Derived, error) {
	var out settings.Derived
	c := &checks{req: Request{Profiles: profiles}, files: tree.Files(), tree: tree}
	stack, _, err := c.stacked()
	if err != nil {
		return out, err
	}
	names := profiles
	if stack != nil {
		names = stack.order
	}
	for _, name := range names {
		p, err := c.installed(name)
		if err != nil {
			return settings.Derived{}, err
		}
		if p.linked {
			continue
		}
		for _, path := range p.list("carry") {
			// A path that cannot be taken stays as written, so that the tree says why.
			if clean, why := settings.CleanDerived(path); why == "" {
				path = clean
			}
			if !slices.ContainsFunc(out.Carry, func(d settings.DerivedPath) bool { return d.Path == path }) {
				out.Carry = append(out.Carry, settings.DerivedPath{Path: path, Install: p.get("install")})
			}
		}
		for _, lock := range p.list("lock") {
			if !slices.Contains(out.Locks, lock) {
				out.Locks = append(out.Locks, lock)
			}
		}
	}
	return out, nil
}

// Unrun are the profiles named, and those they extend, whose checks Reel does not run and leaves to a person: one that is
// a link, or that it does not know and that brings no script. Those in broken end every run at its checks: one that is not
// in the tree, or whose file cannot work. So do maps, those a narrowed run cannot read.
func Unrun(profiles []string, fullRun string, tree Tree) (unrun, broken, maps []string, err error) {
	c := &checks{req: Request{Profiles: profiles}, files: tree.Files(), tree: tree}
	stack, bad, err := c.stacked()
	if err != nil {
		return nil, nil, nil, err
	}
	for _, r := range bad {
		broken = append(broken, r.profile)
	}
	if len(broken) > 0 {
		return nil, broken, nil, nil
	}
	c.stack = stack
	for _, name := range stack.order {
		p := stack.of[name]
		switch {
		case name == "generic":
		case !p.there && !p.linked:
			broken = append(broken, name)
		case stack.pure(name):
		case !stack.runs(name):
			unrun = append(unrun, name)
		default:
			if _, wrong := c.table(name, p); wrong != "" {
				broken = append(broken, name)
				continue
			}
			if fullRun != "ci" || !stack.narrows(name) || !stack.readsMap(name) {
				continue
			}
			_, at, wrong, err := c.maps(name)
			if err != nil {
				return nil, nil, nil, err
			}
			if wrong != "" && !slices.Contains(maps, at) {
				maps = append(maps, at)
			}
		}
	}
	return unrun, broken, maps, nil
}
