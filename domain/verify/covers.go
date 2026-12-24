package verify

// A profile covers a check of another, covers:, and the check runs once, in it (Jig's
// verify/covers.ts); requires: only warns. Both count only for a run that has the base commit's
// tree, and whatever keeps a cover from holding is named and leaves the check where it was.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// cover is a check of the profile owner that runner runs. named is the profile the line of covers:
// names, depth the number of covers on the way to runner.
type cover struct {
	owner, role, runner, named string
	depth                      int
}

// coveredBy is the profile that runs the check in place of its owner, "" for none.
func (c *checks) coveredBy(owner, role string) string {
	for _, h := range c.held {
		if h.owner == owner && h.role == role {
			return h.runner
		}
	}
	return ""
}

// coveredWords is what tells a script which of its checks to leave out.
func (c *checks) coveredWords(owner string) []string {
	var words []string
	for _, h := range c.held {
		if h.owner == owner {
			words = append(words, h.role+"="+h.runner)
		}
	}
	if words == nil {
		return nil
	}
	return []string{"JIG_VERIFY_COVERED=" + strings.Join(words, " ")}
}

// cover settles the covers of the run and gives what the report says of the stack.
func (c *checks) cover() (notes []string, err error) {
	s := c.stack
	if c.req.Main == nil {
		c.held = nil
		return s.notes(), nil
	}
	raw, lifted, warned, err := c.written()
	if err != nil {
		return nil, err
	}
	// A dropped check that is covered runs all the same, so what it covers does too.
	for {
		held, _ := c.resolve(raw)
		rest := lifted[:0:0]
		for _, l := range lifted {
			switch {
			case !slices.ContainsFunc(held, func(h cover) bool { return h.owner == l.runner && h.role == l.role }):
				rest = append(rest, l)
			case !slices.ContainsFunc(raw, func(h cover) bool { return h.owner == l.owner && h.role == l.role }):
				raw = append(raw, l.cover)
			}
		}
		if len(rest) == len(lifted) {
			break
		}
		lifted = rest
	}
	held, refused := c.resolve(raw)
	c.held = held
	notes = append(s.layered(), c.overridden()...)
	notes = append(append(notes, warned...), refused...)
	for _, l := range lifted {
		who := "nothing runs it"
		if runner := c.stillRuns(l, lifted); runner != "" {
			who = runner + " runs it"
		}
		notes = append(notes, fmt.Sprintf("%[1]s:%[2]s is dropped by %[3]s, so %[1]s no longer covers %[4]s:%[2]s; %[5]s", l.runner, l.role, l.dropper, l.owner, who))
	}
	required, err := c.requires()
	return append(notes, required...), err
}

// liftedCover is one that a layer dropping the check of its runner took away.
type liftedCover struct {
	cover
	dropper string
}

// written are the covers as the profiles of the run write them that can hold, the first profile of
// the run to cover a check taking it.
func (c *checks) written() (raw []cover, lifted []liftedCover, warned []string, err error) {
	s := c.stack
	for _, by := range s.order {
		p := s.of[by]
		for _, item := range p.list("covers") {
			warn := func(format string, args ...any) {
				warned = append(warned, fmt.Sprintf("profile '%s' covers '%s', ", by, item)+fmt.Sprintf(format, args...))
			}
			named, role, _ := strings.Cut(item, ":")
			if !profileName.MatchString(named) || !roleName.MatchString(role) {
				warn("which is not <profile>:<check>; ignored")
				continue
			}
			if _, ok := s.of[named]; !ok || !slices.Contains(s.order, named) {
				warn("but '%s' is not in this run, so nothing is covered", named)
				continue
			}
			owner, chain := named, s.chain(named)
			if o := s.owner(role, chain); o != "" {
				owner = o
			} else if len(chain) > 1 && s.pure(named) {
				warn("but no profile of %s's chain names a check '%s' (checks:), so nothing is covered", named, role)
				continue
			}
			switch {
			case owner == by || slices.ContainsFunc(raw, func(h cover) bool { return h.owner == owner && h.role == role }):
			case !s.runs(owner):
				warn("but Reel does not run '%s', so nothing is covered", owner)
			case !s.runs(by):
				warn("but Reel does not run '%s', so it still runs", by)
			case c.edits(by):
				warned = append(warned, fmt.Sprintf("profile '%s' is changed here, so '%s:%s' runs beside what it covers", by, owner, role))
			case c.editedTo(chain, owner) != "":
				warned = append(warned, fmt.Sprintf("profile '%s' is changed here, so '%s:%s' runs beside what '%s' covers", c.editedTo(chain, owner), owner, role, by))
			case !c.applies(p.profile):
				warn("but its detect matches nothing in the tree, so it still runs")
			case !slices.Contains(s.of[owner].list("checks"), role):
				warn("but '%s' names no check '%s' (checks:), so it still runs", owner, role)
			default:
				h := cover{owner: owner, role: role, runner: by, named: named}
				if layer := dropper(s.changes(by), role); layer != "" {
					lifted = append(lifted, liftedCover{h, layer})
				} else {
					raw = append(raw, h)
				}
			}
		}
	}
	return raw, lifted, warned, nil
}

// runs says that Reel has something to run for the profile.
func (s *stack) runs(name string) bool {
	p := s.of[name]
	return !p.linked && (p.script || modules[name] != nil && p.there)
}

// edits says that the change touches what says how the profile checks: its folder, or that of a
// layer over it. The task's own tree may then not take a check away from another.
func (c *checks) edits(name string) bool {
	for _, layer := range c.stack.order {
		if slices.Contains(c.stack.chain(layer), name) && c.editsFolder(layer) {
			return true
		}
	}
	return false
}

// editedTo is the first profile from the one covers: names to the owner of the check that the change
// touches, "" for none: it may have led the cover to a check the base commit covers with nothing.
func (c *checks) editedTo(chain []string, owner string) string {
	for _, name := range chain {
		if c.editsFolder(name) {
			return name
		}
		if name == owner {
			break
		}
	}
	return ""
}

func (c *checks) editsFolder(name string) bool {
	dir := ".ai/profiles/" + name
	return slices.ContainsFunc(c.req.Changed, func(f string) bool { return f == dir || strings.HasPrefix(f, dir+"/") })
}

// outside are the folders in which no stack has its source.
var outside = []string{"node_modules", "vendor", ".venv", "venv", ".dart_tool", ".ai"}

// applies says that the stack of the profile is in the tree: detect is always, absent, or one of its
// globs matches a file or a folder.
func (c *checks) applies(p profile) bool {
	if value := p.get("detect"); value == "" || value == "always" {
		return true
	}
	var globs []string
	for _, glob := range p.list("detect") {
		globs = append(globs, strings.ReplaceAll(strings.ReplaceAll(glob, "**/", "*"), "**", "*"))
	}
	for file := range c.files {
		parts := strings.Split(file, "/")
		for i := range parts {
			if slices.Contains(outside, parts[i]) {
				break
			}
			if matches(strings.Join(parts[:i+1], "/"), globs...) {
				return true
			}
		}
	}
	return false
}

// readsMap says that the profile reads its maps, as a module of Reel's always does; narrows that it
// narrows to the change.
func (s *stack) readsMap(name string) bool {
	return !s.of[name].script || slices.Contains(s.of[name].list("scope"), "map")
}

func (s *stack) narrows(name string) bool {
	return !s.of[name].script || slices.Contains(s.of[name].list("scope"), "changed")
}

// resolve follows each cover to the profile that runs the check. A circle holds a cover back, and so
// does a map that would be lost: no other cover then leads through it.
func (c *checks) resolve(raw []cover) (held []cover, refused []string) {
	raw = slices.Clone(raw)
	var lost []string
	for {
		held, refused = c.follow(raw)
		i := slices.IndexFunc(held, func(h cover) bool { return c.losesMap(h) != "" })
		if i < 0 {
			return held, append(lost, refused...)
		}
		h := held[i]
		lost = append(lost, fmt.Sprintf("profile '%s' runs '%s:%s' but reads no map, so %s keeps '%[2]s' running it", h.runner, h.owner, h.role, c.losesMap(h)))
		raw = slices.DeleteFunc(raw, func(o cover) bool { return o.owner == h.owner && o.role == h.role })
	}
}

// losesMap is the map of the owner that the runner of its tests would not read, "" for none.
func (c *checks) losesMap(h cover) string {
	s := c.stack
	if c.req.FullRun != "ci" || h.role != "tests" || !s.readsMap(h.owner) || !s.narrows(h.runner) || s.readsMap(h.runner) {
		return ""
	}
	for _, name := range append(c.layerMaps(h.owner), h.owner) {
		if _, ok := c.files[".ai/verify/"+name+".map"]; ok {
			return ".ai/verify/" + name + ".map"
		}
	}
	return ""
}

// follow goes from each cover to the profile that covers its runner's check, and on.
func (c *checks) follow(raw []cover) (held []cover, refused []string) {
next:
	for _, h := range raw {
		seen := []string{h.owner, h.runner}
		h.depth = 1
		for {
			i := slices.IndexFunc(raw, func(o cover) bool { return o.owner == h.runner && o.role == h.role })
			if i < 0 {
				break
			}
			if slices.Contains(seen, raw[i].runner) {
				refused = append(refused, fmt.Sprintf("profile '%s' covers '%s:%s' in a circle of covers that runs it nowhere; ignored, so it still runs",
					seen[1], h.owner, h.role))
				continue next
			}
			h.runner = raw[i].runner
			h.depth++
			seen = append(seen, h.runner)
		}
		held = append(held, h)
	}
	return held, refused
}

// stillRuns is the profile that runs the check a lifted cover was of, "" for none.
func (c *checks) stillRuns(l liftedCover, lifted []liftedCover) string {
	name, seen := l.owner, []string{}
	for !slices.Contains(seen, name) {
		seen = append(seen, name)
		if by := c.coveredBy(name, l.role); by != "" {
			return by
		}
		i := slices.IndexFunc(lifted, func(o liftedCover) bool { return o.runner == name && o.role == l.role })
		if i < 0 {
			break
		}
		name = lifted[i].owner
	}
	if dropper(c.stack.changes(name), l.role) != "" {
		return ""
	}
	return name
}

// overridden names the changes of a layer to a check that runs elsewhere. The layers from the one
// covers: names down go with the check.
func (c *checks) overridden() (out []string) {
	for _, h := range c.held {
		for _, change := range c.stack.changes(h.owner) {
			named := c.stack.chain(h.named)
			if i := slices.Index(named, h.owner); i >= 0 {
				named = named[:i+1]
			}
			if change.role != h.role || slices.Contains(named, change.layer) {
				continue
			}
			note := fmt.Sprintf("%s overrides %s:%s, but %s runs it in this run (covers), so the override has no effect", change.layer, h.owner, h.role, h.runner)
			if !slices.Contains(out, note) {
				out = append(out, note)
			}
		}
	}
	return out
}

// requires warns of what a profile asks to have beside it, as the base commit has it. Nothing is
// installed or looked for.
func (c *checks) requires() (out []string, err error) {
	files := c.req.Main.Files()
	for _, name := range c.stack.order {
		file := ".ai/profiles/" + name + "/profile.yaml"
		if _, ok := files[file]; !ok || files[file] {
			continue
		}
		text, err := c.req.Main.Read(file)
		if err != nil {
			return nil, err
		}
		for _, required := range (profile{string(text)}).list("requires") {
			if !slices.Contains(c.stack.order, required) {
				out = append(out, fmt.Sprintf("profile '%s' requires '%s', which is not active", name, required))
			}
		}
	}
	return out, nil
}

// mapOwners are the profiles whose maps narrow the run of one: its layers, itself, then those whose
// tests it covers, the nearest first, each behind its layers.
func (c *checks) mapOwners(name string) []string {
	out := append(c.layerMaps(name), name)
	var handed []cover
	for _, h := range c.held {
		if h.runner == name && h.role == "tests" && c.stack.readsMap(h.owner) {
			handed = append(handed, h)
		}
	}
	slices.SortFunc(handed, func(a, b cover) int { return cmp.Or(a.depth-b.depth, strings.Compare(a.owner, b.owner)) })
	for _, h := range handed {
		for _, owner := range append(c.layerMaps(h.owner), h.owner) {
			if !slices.Contains(out, owner) {
				out = append(out, owner)
			}
		}
	}
	return out
}

// ofRole says that a line is of a check of the role.
func ofRole(l line, role string) bool {
	return l.check == role || strings.HasPrefix(l.check, role+" (")
}

// byTool says that a line is of a check skipped for something else than the scope.
func byTool(l line) bool { return l.state == "skip" && !strings.Contains(l.text, ": skip (scope:") }

// ranNothing blocks a covered check that neither its owner nor the profile covering it ran.
func (c *checks) ranNothing(report *Report) {
	of := func(name string) *result {
		if i := slices.IndexFunc(report.results, func(r *result) bool { return !r.hook && r.profile == name }); i >= 0 {
			return report.results[i]
		}
		return &result{profile: name}
	}
	ran := func(l line) bool { return l.state != "skip" }
	for _, h := range c.held {
		owner, lines := of(h.owner), of(h.runner).lines
		if slices.ContainsFunc(owner.lines, func(l line) bool { return ran(l) && ofRole(l, h.role) }) {
			continue
		}
		named := slices.DeleteFunc(slices.Clone(lines), func(l line) bool { return !ofRole(l, h.role) })
		var nothing bool
		switch {
		case len(named) > 0:
			nothing = !slices.ContainsFunc(named, ran) && slices.ContainsFunc(named, byTool)
		case len(lines) == 0 || !slices.ContainsFunc(lines, ran) && slices.ContainsFunc(lines, byTool):
			nothing = true
		default:
			var skipped []string
			for _, l := range lines {
				// One that a layer dropped may be the check that was handed over.
				if byTool(l) || strings.Contains(l.text, ": skip (scope: dropped by ") {
					skipped = append(skipped, l.text)
				}
			}
			if skipped != nil {
				report.notes = append(report.notes, fmt.Sprintf("%s covers %s:%s and names no check of it; it skipped: %s",
					h.runner, h.owner, h.role, strings.Join(skipped, ", ")))
			}
		}
		if !nothing {
			continue
		}
		if !slices.Contains(report.results, owner) {
			report.results = append(report.results, owner)
		}
		owner.line(h.role, "blocked", h.runner+" covers it and ran nothing")
	}
}
