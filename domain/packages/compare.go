package packages

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
)

// told are the fields of a package that tell about it and change nothing of it.
var told = []string{"license", "funding", "deprecated", "engines", "dev", "optional", "devOptional", "peer", "extraneous"}

// Change is a package that one of two locks has otherwise than the other. Without Before it is added,
// without After removed; without both the lock itself differs beside its packages. Where both show the
// same, the lock says something else of it than it did.
type Change struct{ Before, After *Package }

// Diff is how one lock differs from another, nothing only when they bring the same. Lock{} stands for a
// project without a lock. A lock that could not be read must not come here as one: what it changes is unknown.
func Diff(before, after Lock) []Change {
	var out []Change
	was := places(before)
	for place, now := range places(after) {
		old := was[place]
		delete(was, place)
		if old == nil {
			out = append(out, Change{After: now})
		} else if !reflect.DeepEqual(without(old.entry, told...), without(now.entry, told...)) {
			out = append(out, Change{old, now})
		}
	}
	for _, old := range was {
		out = append(out, Change{Before: old})
	}
	slices.SortFunc(out, func(a, b Change) int {
		return strings.Compare(cmp.Or(a.After, a.Before).Place, cmp.Or(b.After, b.Before).Place)
	})
	if !reflect.DeepEqual(before.rest, after.rest) {
		out = append(out, Change{})
	}
	return out
}

func places(l Lock) map[string]*Package {
	out := map[string]*Package{}
	for i := range l.Packages {
		out[l.Packages[i].Place] = &l.Packages[i]
	}
	return out
}

// Installed compares the lock with node_modules/.package-lock.json, the record npm leaves of what it
// installed. The folder holds the lock only when nothing differs; absent are the optional packages it does
// without. It does not say that the lock may be installed, which Refusal does, nor anything of Claimed.
func (l Lock) Installed(record []byte) (differs, absent []string) {
	top, err := object(record)
	if l.rest == nil {
		err = errUnread
	}
	var there map[string]map[string]any
	if err == nil {
		there, err = npmEntries(top)
	}
	if err != nil {
		return []string{err.Error()}, nil
	}
	for _, name := range l.Missing {
		differs = append(differs, name+": not in the lock")
	}
	for _, p := range l.Packages {
		entry, is := there[p.Place]
		delete(there, p.Place)
		switch {
		case !is && p.Optional:
			absent = append(absent, shown(p.Place))
		case !is:
			differs = append(differs, shown(p.Place)+": not in the folder")
		case !p.is(entry):
			differs = append(differs, shown(p.Place)+": another one in the folder")
		}
	}
	for place := range there {
		if !l.folders[place] {
			differs = append(differs, shown(place)+": only in the folder")
		}
	}
	slices.Sort(differs)
	return differs, absent
}

// is reports whether an entry of the record is this very package.
func (p Package) is(entry map[string]any) bool {
	text := func(key string) string { s, _ := entry[key].(string); return s }
	if link, _ := entry["link"].(bool); p.link || link {
		return p.link == link && p.address == text("resolved")
	}
	return p.Version != "" && p.Version == text("version") && p.content == text("integrity") &&
		(p.content != "" || p.bundled && text("resolved") == "")
}
