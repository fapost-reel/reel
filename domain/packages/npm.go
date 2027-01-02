package packages

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

const modules = "node_modules"

var (
	npmName    = regexp.MustCompile(`^(@[A-Za-z0-9~-][A-Za-z0-9._~-]*/)?[A-Za-z0-9~-][A-Za-z0-9._~-]*$`)
	npmVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
	folderName = regexp.MustCompile(`^[A-Za-z0-9_@][A-Za-z0-9_@. +-]*(/[A-Za-z0-9_@][A-Za-z0-9_@. +-]*)*$`)
	// elsewhere is an address, a folder or a file where a version or a tag is expected.
	elsewhere = regexp.MustCompile(`(?i)[/\\:]|^\.|\.(tgz|tar|tar\.gz)$`)
	// npmFields are what npm writes of a package. hasShrinkwrap is left out on purpose: such a package
	// brings a lock of its own, and npm installs what that one says.
	npmFields = map[string]string{"name": "s", "version": "s", "resolved": "s", "integrity": "s", "link": "b", "inBundle": "b",
		"hasInstallScript": "b", "dev": "b", "optional": "b", "devOptional": "b", "peer": "b", "extraneous": "b", "dependencies": "o",
		"optionalDependencies": "o", "peerDependencies": "o", "peerDependenciesMeta": "o", "bundleDependencies": "l", "bin": "so",
		"os": "sl", "cpu": "sl", "libc": "sl", "engines": "", "license": "", "funding": "", "deprecated": "", "workspaces": ""}
	npmLink = map[string]string{"resolved": "s", "link": "b", "dev": "b", "optional": "b", "devOptional": "b", "peer": "b", "extraneous": "b"}
	npmTop  = map[string]string{"name": "s", "version": "s", "lockfileVersion": "", "requires": "b", "packages": "o", "dependencies": "o"}
	// npmEvents are the scripts of the project itself that `npm ci` runs.
	npmEvents = []string{"preinstall", "install", "postinstall", "prepublish", "preprepare", "prepare", "postprepare"}
)

// node is a package while the lock is read.
type node struct {
	Package
	// brings are the names it says its archive holds, inside the package whose archive holds it.
	brings map[string]bool
	inside *node
	asked  []request
	// met says that something asks for it, needed that it cannot be left out.
	met, needed bool
}

// request is what a package, or a folder of the project, asks for.
type request struct {
	from, name, spec     string
	needed, peer, folder bool
	to                   *node
}

type npmLock struct {
	Lock
	project
	entries  map[string]map[string]any
	at       map[string]*node
	requests []request
}

// ReadNPM reads package-lock.json of a folder with the manifests and .npmrc beside it.
func ReadNPM(files fs.FS) (Lock, error) {
	l := &npmLock{Lock: Lock{folders: map[string]bool{"": true}}, project: project{files, map[string]map[string][]fs.DirEntry{}}, at: map[string]*node{}}
	top, err := l.object("package-lock.json")
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrNoLock
	} else if err == nil {
		l.entries, err = npmEntries(top)
	}
	if err != nil {
		return Lock{}, err
	}
	if l.holds(".", "npm-shrinkwrap.json") {
		l.refuse("npm-shrinkwrap.json lies beside the lock, and npm takes it instead")
	}
	settings, err := l.read(".npmrc")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Lock{}, err
	}
	l.npmrc(string(settings))
	// The part of a version 2 lock that npm 6 reads stays in rest: a change there alone is a change too.
	l.rest = without(top, "packages", "name", "version")
	places := slices.Sorted(maps.Keys(l.entries))
	for _, place := range places {
		l.take(place)
	}
	for folder := range l.folders {
		if err := l.manifest(folder); err != nil {
			return Lock{}, err
		}
	}
	l.follow()
	for _, place := range places {
		if p := l.at[place]; p != nil {
			l.check(p)
			l.Packages = append(l.Packages, p.Package)
		} else if !l.folders[place] {
			l.refuse("%s: no link of the lock leads to this folder", shown(place))
		}
	}
	l.strange("the lock", &fields{of: top}, npmTop)
	for _, list := range []*[]string{&l.Refused, &l.Missing, &l.Claimed, &l.Scripts} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return l.Lock, nil
}

// npmEntries are the entries of a lock or of a folder's record by their place, each in a place of its own.
func npmEntries(top map[string]any) (map[string]map[string]any, error) {
	packages, ok := top["packages"].(map[string]any)
	if v, _ := top["lockfileVersion"].(json.Number); !ok || v != "2" && v != "3" {
		return nil, fmt.Errorf("%w: the lock is not of version 2 or 3, which npm 7 and newer write", ErrUnreadable)
	}
	out, seen := map[string]map[string]any{}, map[string]bool{}
	for place, v := range packages {
		entry, ok := v.(map[string]any)
		home, name := split(place)
		parent, there := packages[home].(map[string]any)
		stray := !npmName.MatchString(name) || home != "" && !there || parent["link"] != nil
		if !ok || len(place) > maxPlace || name == "" && place != "" && !isFolder(place) || name != "" && stray {
			return nil, fmt.Errorf("%w: the lock has an entry out of place: %s", ErrUnreadable, shown(place))
		}
		low := strings.ToLower(place)
		if seen[low] {
			return nil, fmt.Errorf("%w: two entries of the lock go to one folder: %s", ErrUnreadable, shown(place))
		}
		out[place], seen[low] = entry, true
	}
	return out, nil
}

// split parts a place into the one it is under and the package's name there; a folder has no name.
func split(place string) (home, name string) {
	at := strings.LastIndex("/"+place, "/"+modules+"/")
	if at < 0 {
		return "", ""
	}
	return strings.TrimSuffix(place[:at], "/"), place[at+len(modules)+1:]
}

func isFolder(name string) bool {
	return folderName.MatchString(name) && !slices.Contains(strings.Split(strings.ToLower(name), "/"), modules)
}

// take reads one entry of the lock.
func (l *npmLock) take(place string) {
	entry := l.entries[place]
	_, name := split(place)
	if name == "" {
		// What a folder of the project asks for is read from its own manifest.
		l.rest["folder "+place] = without(entry, append([]string{"name", "version"}, told...)...)
		return
	}
	f := &fields{of: entry}
	p := &node{brings: map[string]bool{}, Package: Package{Place: place, Name: field[string](f, "name"),
		Version: field[string](f, "version"), Script: field[bool](f, "hasInstallScript"), entry: entry,
		address: field[string](f, "resolved"), content: field[string](f, "integrity"), link: field[bool](f, "link")}}
	l.at[place] = p
	for _, v := range field[[]any](f, "bundleDependencies") {
		name, is := v.(string)
		if !is {
			f.wrong = append(f.wrong, "bundleDependencies")
		}
		p.brings[name] = true
	}
	if p.Name == "" {
		p.Name = name
	} else if p.Name != name {
		p.Alias = name
	}
	if p.link {
		l.folders[p.address] = true
		l.strange(shown(place), f, npmLink)
		return
	}
	l.ask(f, place, false, "dependencies", "optionalDependencies", "peerDependencies")
	l.strange(shown(place), f, npmFields)
}

// strange refuses fields that npm does not write, or not of this kind.
func (l *npmLock) strange(what string, f *fields, known map[string]string) {
	if keys := f.unknown(known); len(keys) > 0 {
		l.refuse("%s holds what Reel does not know: %s", what, strings.Join(keys, ", "))
	}
}

// manifest reads the package.json of a folder of the project: what it asks for and which scripts it has.
func (l *npmLock) manifest(folder string) error {
	if folder != "" && (!isFolder(folder) || l.entries[folder] == nil) {
		delete(l.folders, folder)
		return nil
	}
	name := path.Join(folder, "package.json")
	of, err := l.object(name)
	if err != nil {
		return err
	}
	f := &fields{of: of}
	kinds := []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"}
	l.ask(f, folder, true, kinds...)
	// The lock keeps a copy of what the manifest asked for when it was made.
	copied, then := &fields{of: l.entries[folder]}, map[string]bool{}
	for _, kind := range kinds {
		for name, spec := range copied.names(kind) {
			then[name+"@"+spec] = true
		}
	}
	for _, kind := range kinds {
		for name, spec := range f.names(kind) {
			if !then[name+"@"+spec] {
				l.Missing = append(l.Missing, shown(name))
			}
		}
	}
	scripts := field[map[string]any](f, "scripts")
	for _, event := range npmEvents {
		if _, there := scripts[event]; there {
			l.Scripts = append(l.Scripts, name+": "+event)
		}
	}
	if l.holds(path.Join(".", folder), "binding.gyp") {
		l.Scripts = append(l.Scripts, path.Join(folder, "binding.gyp")+": install")
	}
	if l.holds(path.Join(".", folder), modules) {
		l.refuse("the commit itself holds %s", path.Join(folder, modules))
	}
	if over, there := of["overrides"]; there && folder == "" {
		l.override(over)
	}
	if len(f.wrong) > 0 {
		l.refuse("%s holds what Reel does not know: %s", name, strings.Join(f.wrong, ", "))
	}
	return nil
}

// ask notes the requests of the given kinds.
func (l *npmLock) ask(f *fields, from string, folder bool, kinds ...string) {
	optional, meta := f.names("optionalDependencies"), field[map[string]any](f, "peerDependenciesMeta")
	for _, kind := range kinds {
		for name, spec := range f.names(kind) {
			_, loose := optional[name]
			loose = loose && kind != "devDependencies"
			if kind == "peerDependencies" {
				about := &fields{of: field[map[string]any](&fields{of: meta}, name)}
				loose = field[bool](about, "optional")
				f.wrong = append(f.wrong, about.wrong...)
			}
			l.requests = append(l.requests, request{from: from, name: name, spec: spec, needed: !loose, peer: kind == "peerDependencies", folder: folder})
		}
	}
}

// override refuses an override that takes a package from elsewhere or under another name: for which requests
// it holds is npm's to say. "$name" repeats what the project asks itself, which is checked there.
func (l *npmLock) override(rule any) {
	switch rule := rule.(type) {
	case map[string]any:
		for _, inner := range rule {
			l.override(inner)
		}
	default:
		text, is := rule.(string)
		if name, repeats := strings.CutPrefix(text, "$"); repeats && npmName.MatchString(name) {
			return
		}
		if name, known := wanted("", text); !is || name != "" || !known {
			l.refuse("an override of package.json is no version: a package from elsewhere, or under another name")
		}
	}
}

// wanted is the package a request means by its name and range, false when it does not mean the registry.
func wanted(name, spec string) (string, bool) {
	spec = strings.TrimSpace(spec)
	if len(spec) > 4 && strings.EqualFold(spec[:4], "npm:") {
		name, spec = spec[4:], ""
		if at := strings.LastIndex(name, "@"); at > 0 {
			name, spec = name[:at], name[at+1:]
		}
		if !npmName.MatchString(name) {
			return "", false
		}
	}
	return name, !elsewhere.MatchString(spec)
}

// follow goes along the requests from the project's folders: which packages are asked for, which of them
// must be there, and which npm takes out of the archive of another. Each package is passed a few times at
// most, however the lock is made.
func (l *npmLock) follow() {
	slices.SortFunc(l.requests, func(a, b request) int {
		return cmp.Or(strings.Compare(a.from, b.from), strings.Compare(a.name, b.name))
	})
	by, under := map[string][]request{}, map[string]map[string]*node{}
	places := slices.Sorted(maps.Keys(l.at))
	for _, place := range places {
		home, name := split(place)
		if under[home] == nil {
			under[home] = map[string]*node{}
		}
		under[home][name] = l.at[place]
	}
	// A request is answered as Node looks for it: in the place it is made in, then ever higher.
	var higher []map[string]*node
	for i := range l.requests {
		r := &l.requests[i]
		if i == 0 || r.from != l.requests[i-1].from {
			higher = nil
			for at := r.from; at != ""; at = strings.TrimPrefix(path.Dir("/"+at), "/") {
				if under[at] != nil {
					higher = append(higher, under[at])
				}
			}
			higher = append(higher, under[""])
		}
		for _, names := range higher {
			if r.to = names[r.name]; r.to != nil {
				r.to.asked = append(r.to.asked, *r)
				by[r.from] = append(by[r.from], *r)
				break
			}
		}
	}
	var visit func(from string, needed bool)
	visit = func(from string, needed bool) {
		for _, r := range by[from] {
			needs := needed && r.needed
			if !r.to.met || needs && !r.to.needed {
				r.to.met, r.to.needed = true, r.to.needed || needs
				visit(r.to.Place, needs)
			}
		}
	}
	for folder := range l.folders {
		visit(folder, true)
	}
	// By npm's own rule a package is in the archive of the one it lies under when that one names it, or
	// something from that archive asks for it, and then so is all that lies under it.
	var bring func(p, out *node)
	bring = func(p, out *node) {
		if p.inside != nil {
			return
		}
		p.inside = out
		l.Claimed = append(l.Claimed, p.Place)
		for _, name := range slices.Sorted(maps.Keys(under[p.Place])) {
			bring(under[p.Place][name], out)
		}
		for _, r := range by[p.Place] {
			if home, _ := split(r.to.Place); home == out.Place {
				bring(r.to, out)
			}
		}
	}
	for _, place := range places {
		for _, name := range slices.Sorted(maps.Keys(l.at[place].brings)) {
			if p := under[place][name]; p != nil {
				bring(p, cmp.Or(l.at[place].inside, l.at[place]))
			}
		}
	}
	project := &node{}
	for _, r := range l.requests {
		from := cmp.Or(l.at[r.from], project)
		switch {
		case r.to != nil, !r.needed, r.peer && l.LegacyPeers:
		case from.brings[r.name]:
			// npm lists what an archive brings only where it unpacked it.
			l.Claimed = append(l.Claimed, r.from+"/"+modules+"/"+r.name)
		default:
			l.Missing = append(l.Missing, shown(r.name))
		}
	}
}

// check refuses a package that is not the one asked for, which npm installs under that name without a word,
// and one whose place of origin or content is not pinned.
func (l *npmLock) check(p *node) {
	const registry = "registry.npmjs.org"
	refuse := func(why string, args ...any) { l.refuse("%s: "+why, append([]any{shown(p.Place)}, args...)...) }
	own := slices.ContainsFunc(p.asked, func(r request) bool { return !r.peer })
	for _, r := range p.asked {
		name, known := wanted(r.name, r.spec)
		to, local := strings.CutPrefix(r.spec, "file:")
		switch {
		// A peer names what it works with, and the project may give it a fork of that.
		case own && r.peer, p.link && known, p.link && local && r.folder && path.Join(r.from, to) == p.address:
		case p.link || !known:
			refuse("it is asked for from elsewhere than %s", registry)
		case name != p.Name:
			refuse("the lock puts %s where %s is asked for", shown(p.Name), shown(name))
		}
	}
	// A folder of the project may be linked without being asked for by name.
	p.Optional, p.Source = !p.needed && !p.link, address(p.address)
	if !p.met && !p.link {
		refuse("nothing asks for it")
	}
	hash, pinned := strings.CutPrefix(p.content, "sha512-")
	sum, err := base64.StdEncoding.DecodeString(hash)
	switch {
	case p.link && p.address != "" && l.folders[p.address]:
		p.Source = p.address
	case p.link:
		refuse("it is a link, and to no folder of the project")
	case !npmName.MatchString(p.Name) || !npmVersion.MatchString(p.Version):
		refuse("its name or version is none of the registry")
	case p.inside != nil:
		p.bundled, p.Source = true, "inside "+p.inside.Name+", as the lock claims"
		if p.address != "" || p.content != "" {
			refuse("it comes inside another package, and the lock names an address for it")
		}
	case p.address != fmt.Sprintf("https://%s/%s/-/%s-%s.tgz", registry, p.Name, path.Base(p.Name), p.Version):
		refuse("its address is not its own at %s: %s", registry, p.Source)
	case !pinned || err != nil || len(sum) != 64 || base64.StdEncoding.EncodeToString(sum) != hash:
		refuse("the lock has no sha512 of it")
	default:
		p.Source = registry
	}
}
