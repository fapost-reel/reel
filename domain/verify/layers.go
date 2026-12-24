package verify

// Layers over a profile, extends, as Jig resolves them (scripts/lib/profiles.sh): the stack and its
// order, what a layer may say of its base's checks, and the table a profile is run by.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// installed is a profile of the tree.
type installed struct {
	profile
	script, linked, there bool
}

func (c *checks) installed(name string) (installed, error) {
	dir := ".ai/profiles/" + name
	p := installed{linked: c.files[".ai"] || c.files[".ai/profiles"] || c.files[dir] || c.files[dir+"/profile.yaml"]}
	_, p.script = c.files[dir+"/verify.sh"]
	for file := range c.files {
		p.there = p.there || strings.HasPrefix(file, dir+"/")
	}
	var err error
	p.text, err = c.read(dir + "/profile.yaml")
	return p, err
}

// stack is the profiles of a run with what extends brings, a layer before its base.
type stack struct {
	order []string
	base  map[string]string
	of    map[string]installed
}

// pure says that a profile is a layer alone: it extends and has no check of its own, neither a
// script nor a module of Reel's.
func (s *stack) pure(name string) bool {
	p := s.of[name]
	return !p.linked && !p.script && modules[name] == nil && p.get("extends") != ""
}

// chain is a profile, its base, that one's base, and so on.
func (s *stack) chain(name string) []string {
	out := []string{name}
	for base := s.base[name]; base != ""; base = s.base[base] {
		out = append(out, base)
	}
	return out
}

// owner is the profile of the chain whose check a role is, "" for none.
func (s *stack) owner(role string, chain []string) string {
	for _, name := range chain {
		if !s.pure(name) && slices.Contains(s.of[name].list("checks"), role) {
			return name
		}
	}
	return ""
}

// stacked resolves the stack of the profiles and checks its layers. A result with a line says why
// nothing may run.
func (c *checks) stacked() (*stack, []*result, error) {
	s := &stack{base: map[string]string{}, of: map[string]installed{}}
	var order []string
	refuse := func(layer, state, format string, args ...any) (*stack, []*result, error) {
		r := &result{profile: layer}
		r.line("profile.yaml", state, fmt.Sprintf(format, args...))
		return nil, []*result{r}, nil
	}
	load := func(name string) (installed, error) {
		p, ok := s.of[name]
		if ok {
			return p, nil
		}
		p, err := c.installed(name)
		s.of[name] = p
		return p, err
	}
	for _, name := range c.req.Profiles {
		var chain []string
		for cur := name; ; {
			if slices.Contains(chain, cur) {
				return refuse(cur, "fail", "extends cycle: %s", strings.Join(append(chain, cur), " -> "))
			}
			chain = append(chain, cur)
			if slices.Contains(order, cur) {
				break
			}
			order = append(order, cur)
			p, err := load(cur)
			if err != nil {
				return nil, nil, err
			}
			base := p.get("extends")
			switch {
			case p.linked || base == "":
			case strings.HasPrefix(base, "["):
				return refuse(cur, "fail", "extends names one profile, not a list (%s)", base)
			case !profileName.MatchString(base):
				return refuse(cur, "fail", "extends '%s' is not a profile name", base)
			case base == "generic":
				return refuse(cur, "fail", "extends 'generic', which is always first and is no base")
			default:
				if p, err = load(base); err != nil {
					return nil, nil, err
				} else if !p.there && !p.linked {
					return refuse(cur, "blocked", "extends '%s', and there is no .ai/profiles/%s in the tree", base, base)
				}
				s.base[cur] = base
				cur = base
				continue
			}
			break
		}
	}
	// Otherwise the order is the one the names were met in.
	for len(s.order) < len(order) {
		i := slices.IndexFunc(order, func(n string) bool {
			return !slices.Contains(s.order, n) && !slices.ContainsFunc(order, func(layer string) bool {
				return s.base[layer] == n && !slices.Contains(s.order, layer)
			})
		})
		s.order = append(s.order, order[i])
	}
	var bad []*result
	claims := map[string][]string{}
	for _, name := range s.order {
		if s.base[name] == "" {
			continue
		}
		if why := s.checkLayer(name, claims); why != "" {
			r := &result{profile: name}
			r.line("profile.yaml", "fail", why)
			bad = append(bad, r)
		}
	}
	return s, bad, nil
}

// table is a profile's own table, where a layer may also name a role of its bases.
func (s *stack) table(name string) ([]row, string) {
	chain, p := s.chain(name), s.of[name]
	if len(chain) == 1 {
		return p.table(nil, "")
	}
	var own, bases []string
	if !s.pure(name) {
		own = p.list("checks")
	}
	for _, base := range chain[1:] {
		if s.pure(base) {
			continue
		}
		for _, role := range s.of[base].list("checks") {
			if !slices.Contains(own, role) {
				bases = append(bases, role)
			}
		}
	}
	return p.table(bases, name+"'s chain ("+strings.Join(chain[1:], ", ")+")")
}

// checkLayer is the first thing wrong with a layer's table, "" when it can work. claims are the
// checks of a base that the layers before it change.
func (s *stack) checkLayer(name string, claims map[string][]string) string {
	chain, p := s.chain(name), s.of[name]
	at := func(line int, format string, args ...any) string {
		return "profile.yaml:" + strconv.Itoa(line) + ": " + fmt.Sprintf(format, args...)
	}
	if s.pure(name) && len(p.list("checks")) > 0 {
		line := 1 + slices.IndexFunc(strings.Split(p.text, "\n"), func(l string) bool { return strings.HasPrefix(l, "checks:") })
		return at(line, "a layer with no verify.sh runs no check of its own, so checks: must be empty; its checks.<role>.* rows name roles of its bases")
	}
	if _, bad := s.table(name); bad != "" {
		return "profile.yaml:" + bad
	}
	var claimed []string
	for _, r := range p.rows() {
		owner := s.owner(r.role, chain)
		if owner == "" || owner == name {
			continue
		}
		theirs, key := s.of[owner].rows(), owner+":"+r.role
		if len(theirs) == 0 {
			return at(r.line, "%s declares no check table; an override of %s would not be read", owner, key)
		}
		for _, layer := range chain[1:] {
			if layer == owner {
				break
			}
			if slices.ContainsFunc(s.of[layer].rows(), func(o row) bool { return o.role == r.role && o.field == "drop" }) {
				return at(r.line, "%s is dropped by %s; an override here would never be read", key, layer)
			}
		}
		if r.field == "narrowed" && !slices.ContainsFunc(theirs, func(o row) bool { return o.role == r.role && o.field == "narrowed" }) {
			return at(r.line, "%s does not narrow; a narrowed override would never be read", key)
		}
		if slices.Contains(claimed, key) {
			continue
		}
		claimed = append(claimed, key)
		for _, other := range claims[key] {
			if !slices.Contains(s.chain(other), name) && !slices.Contains(chain, other) {
				return at(r.line, "%s and %s both override %s; %s runs once, so one of them would be ignored", other, name, key, owner)
			}
		}
	}
	for _, key := range claimed {
		claims[key] = append(claims[key], name)
	}
	return ""
}

// change is a field of a check as a layer above the profile has it.
type change struct{ role, field, value, layer string }

// changes are what the layers above a profile say of its checks, the top one winning field by field.
// Of a dropped check only the drop is left.
func (s *stack) changes(name string) (out []change) {
	for frontier := []string{name}; len(frontier) > 0; {
		var above []string
		for _, layer := range s.order {
			if slices.Contains(frontier, s.base[layer]) {
				above = append(above, layer)
			}
		}
		for _, layer := range above {
			for _, r := range s.of[layer].rows() {
				if s.owner(r.role, s.chain(layer)) != name {
					continue
				}
				out = slices.DeleteFunc(out, func(c change) bool { return c.role == r.role && c.field == r.field })
				out = append(out, change{r.role, r.field, r.value, layer})
			}
		}
		frontier = above
	}
	dropped := map[string]bool{}
	for _, c := range out {
		dropped[c.role] = dropped[c.role] || c.field == "drop"
	}
	return slices.DeleteFunc(out, func(c change) bool { return dropped[c.role] && c.field != "drop" })
}

// merged is the table a profile is run by: a row for every check it lists, its own rows with what
// the layers change, and a drop row naming the layer that dropped a check. A profile with no rows
// of its own has no table.
func (s *stack) merged(name string, own []row) []row {
	p := s.of[name]
	if s.base[name] != "" {
		own = slices.DeleteFunc(slices.Clone(own), func(r row) bool { return s.pure(name) || !slices.Contains(p.list("checks"), r.role) })
	}
	if len(own) == 0 {
		return nil
	}
	var out []row
	for _, role := range p.list("checks") {
		out = append(out, row{role: role, field: "listed"})
	}
	changes := s.changes(name)
	used := map[int]bool{}
	for _, r := range own {
		if dropper(changes, r.role) != "" {
			continue
		}
		if i := slices.IndexFunc(changes, func(c change) bool { return c.role == r.role && c.field == r.field }); i >= 0 {
			r.value, used[i] = changes[i].value, true
		}
		out = append(out, r)
	}
	for i, c := range changes {
		switch {
		case c.field == "drop":
			out = append(out, row{role: c.role, field: "drop", value: c.layer})
		case !used[i]:
			out = append(out, row{role: c.role, field: c.field, value: c.value})
		}
	}
	return out
}

func dropper(changes []change, role string) string {
	for _, c := range changes {
		if c.role == role && c.field == "drop" {
			return c.layer
		}
	}
	return ""
}

// layered says what the layers of the stack do.
func (s *stack) layered() (out []string) {
	for _, name := range s.order {
		if s.pure(name) {
			out = append(out, fmt.Sprintf("%s is a layer over %s; its checks run in its bases", name, s.base[name]))
		}
	}
	for _, name := range s.order {
		var roles []string
		changes := s.changes(name)
		for _, c := range changes {
			if c.field != "drop" && !slices.Contains(roles, c.role) {
				roles = append(roles, c.role)
			}
		}
		for _, role := range roles {
			var layers []string
			fields := map[string][]string{}
			for _, c := range changes {
				if c.role != role {
					continue
				}
				if fields[c.layer] == nil {
					layers = append(layers, c.layer)
				}
				fields[c.layer] = append(fields[c.layer], c.field)
			}
			for i, layer := range layers {
				layers[i] = strings.Join(fields[layer], ", ") + " from " + layer
			}
			out = append(out, name+":"+role+": "+strings.Join(layers, "; "))
		}
	}
	return out
}

// notes are those of a run begun before Reel read covers: a check a covers: names runs all the same.
func (s *stack) notes() []string {
	out := s.layered()
	for _, name := range s.order {
		for _, covered := range s.of[name].list("covers") {
			low, role, _ := strings.Cut(covered, ":")
			if _, ok := s.of[low]; !ok {
				continue
			}
			if owner := s.owner(role, s.chain(low)); owner != "" && owner != name && (s.of[owner].script || modules[owner] != nil) {
				out = append(out, fmt.Sprintf("%s covers %s:%s, which Reel does not read; Reel runs it too.", name, owner, role))
			}
		}
	}
	return out
}
