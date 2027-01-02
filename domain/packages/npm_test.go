package packages_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fapost-reel/reel/domain/packages"
)

func TestALockOfTheRegistryIsTaken(t *testing.T) {
	l := read(t, shop())
	if err := l.Refusal(); err != nil {
		t.Fatal(err)
	}
	got := map[string]packages.Package{}
	for _, p := range l.Packages {
		got[p.Place] = p
	}
	if len(got) != len(entries)-2 {
		t.Errorf("%d packages, want %d", len(got), len(entries)-2)
	}
	if p := got["node_modules/old-left"]; p.Name != "left" || p.Alias != "old-left" || p.Version != "0.9.0" {
		t.Errorf("the alias is %+v", p)
	}
	if p := got["node_modules/@s/kit"]; !p.Script || p.Optional || p.Source != "registry.npmjs.org" {
		t.Errorf("the scoped package is %+v", p)
	}
	if p := got["node_modules/native/node_modules/tslib"]; p.Source != "inside native, as the lock claims" || !p.Optional {
		t.Errorf("the bundled package is %+v", p)
	}
	if p := got["node_modules/@shop/ui"]; p.Source != "libs/ui" {
		t.Errorf("the workspace is %+v", p)
	}
}

func TestTheLockOfReelsOwnPagesIsTaken(t *testing.T) {
	l, err := packages.ReadNPM(os.DirFS("../../adapters/delivery/laravel"))
	if err != nil {
		t.Fatal(err)
	}
	// The folder of a person holds node_modules, a commit does not.
	refused := slices.DeleteFunc(slices.Clone(l.Refused), func(s string) bool { return s == "the commit itself holds node_modules" })
	if len(refused) > 0 || len(l.Missing) > 0 || len(l.Packages) != 136 {
		t.Errorf("%d packages, refused %q, missing %q", len(l.Packages), refused, l.Missing)
	}
}

func TestALockIsRefused(t *testing.T) {
	const left = `"resolved": "https://registry.npmjs.org/left/-/left-1.2.3.tgz"`
	for name, c := range map[string]struct{ file, from, to, why string }{
		"git":                           {"", left, `"resolved": "git+ssh://git@github.com/x/left.git#abc"`, "left: its address"},
		"a file":                        {"", left, `"resolved": "file:left.tgz"`, "left: its address"},
		"another host":                  {"", left, `"resolved": "https://registry.npmjs.org.evil.test/left/-/left-1.2.3.tgz"`, "left: its address"},
		"plain http":                    {"", left, `"resolved": "http://registry.npmjs.org/left/-/left-1.2.3.tgz"`, "left: its address"},
		"a query":                       {"", left, `"resolved": "https://registry.npmjs.org/left/-/left-1.2.3.tgz?x"`, "left: its address"},
		"another package's archive":     {"", left, `"resolved": "https://registry.npmjs.org/evil/-/evil-1.2.3.tgz"`, "left: its address"},
		"another version's archive":     {"", left, `"resolved": "https://registry.npmjs.org/left/-/left-1.2.2.tgz"`, "left: its address"},
		"no address":                    {"", left + ",", ``, "left: its address"},
		"an address of another kind":    {"", left, `"resolved": 1`, "left holds what"},
		"no hash":                       {"", `"integrity": "` + sum("left1.2.3") + `"`, `"peer": false`, "left: the lock has no sha512"},
		"a weak hash":                   {"", sum("left1.2.3"), "sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk=", "left: the lock has no sha512"},
		"a second hash":                 {"", sum("left1.2.3"), sum("left1.2.3") + " " + sum("evil"), "left: the lock has no sha512"},
		"a hash with a line break":      {"", sum("left1.2.3"), sum("left1.2.3") + `\n`, "left: the lock has no sha512"},
		"a short hash":                  {"", sum("left1.2.3"), "sha512-AAAA", "left: the lock has no sha512"},
		"a version that is a path":      {"", `"version": "1.2.3"`, `"version": "1.2.3/../../evil"`, "left: its name or version"},
		"a lock inside the package":     {"", `"license": "MIT"`, `"hasShrinkwrap": true`, "left holds what Reel does not know: hasShrinkwrap"},
		"a field nobody knows":          {"", `"license": "MIT"`, `"_resolved": "https://evil.test"`, "left holds what"},
		"a flag that is a text":         {"", `"hasInstallScript": true`, `"hasInstallScript": "yes"`, "kit holds what"},
		"a field of the lock":           {"", `"requires": true`, `"patched": {}`, "the lock holds what"},
		"an alias the project dropped":  {"package.json", `npm:left@0.9.0`, `0.9.0`, "old-left: the lock puts left where old-left is asked for"},
		"another alias in the project":  {"package.json", `npm:left@0.9.0`, `npm:right@0.9.0`, "old-left: the lock puts left where right is asked for"},
		"a package asked for from git":  {"package.json", `"left": "^1.0.0"`, `"left": "someone/left"`, "left: it is asked for from elsewhere"},
		"an override with an alias":     {"package.json", `"workspaces"`, `"overrides": {"kit": {"deep": "npm:evil@1"}}, "workspaces"`, "an override"},
		"an override with an address":   {"package.json", `"workspaces"`, `"overrides": {"deep": "https://evil.test/a.tgz"}, "workspaces"`, "an override"},
		"overrides of another kind":     {"package.json", `"workspaces"`, `"overrides": ["deep"], "workspaces"`, "an override"},
		"dependencies of another kind":  {"package.json", `"^1.0.0"`, `1`, "package.json holds what"},
		"a link out of the project":     {"", `"resolved": "libs/ui"`, `"resolved": "../ui"`, "ui: it is a link, and to no folder"},
		"a link to an absolute path":    {"", `"resolved": "libs/ui"`, `"resolved": "/etc"`, "ui: it is a link, and to no folder"},
		"a link to the project itself":  {"", `"resolved": "libs/ui"`, `"resolved": ""`, "ui: it is a link, and to no folder"},
		"a link to a folder not listed": {"", `"resolved": "libs/ui"`, `"resolved": "libs/other"`, "ui: it is a link, and to no folder"},
		"a folder no link leads to":     {"", `"node_modules/@shop/ui": {"resolved": "libs/ui", "link": true},`, ``, "libs/ui: no link"},
		"a package nobody asks for":     {"package.json", `, "devDependencies": {"old-left": "npm:left@0.9.0"}`, ``, "old-left: nothing asks for it"},
		"something missing":             {"package.json", `"^1.0.0"`, `"^1.0.0", "lodash": "4"`, "the lock does not hold what is asked for: lodash"},
		"something missing below":       {"", `"deep": "^1.0.0"`, `"deep": "^1.0.0", "ghost": "1"`, "the lock does not hold what is asked for: ghost"},
		"missing inside an archive":     {"", `{"tslib": "2"}`, `{"tslib": "2", "evil": "1"}`, "the lock does not hold what is asked for: evil"},
		"bundled only by its own word":  {"", `"bundleDependencies": ["core"], `, ``, "core: its address"},
		"bundled and with an address":   {"", `"version": "1.1.0", "inBundle": true`, `"version": "1.1.0", "inBundle": true, "resolved": "https://evil.test/a.tgz"`, "core: it comes inside another package"},
		"a strange field of a link":     {"", `"link": true`, `"link": true, "integrity": "x"`, "ui holds what Reel does not know: integrity"},
		"a bundled one with a hash":     {"", `"version": "1.1.0", "inBundle": true`, `"version": "1.1.0", "inBundle": true, "integrity": "` + sum("core") + `"`, "core: it comes inside another package"},
		"inBundle as a text":            {"", `"inBundle": true`, `"inBundle": "yes"`, "core holds what Reel does not know: inBundle"},
		"a system that is a number":     {"", `"license": "MIT"`, `"os": 1`, "left holds what Reel does not know: os"},
		"bundled names of other kinds":  {"", `["core"]`, `["core", 1]`, "native holds what Reel does not know: bundleDependencies"},
		"a peer optional by a text":     {"", `{"optional": true}}`, `{"optional": "yes"}}`, "kit holds what Reel does not know: optional"},
		"requires as a text":            {"", `"requires": true`, `"requires": "x"`, "the lock holds what Reel does not know: requires"},
		"another hash":                  {"", sum("left1.2.3"), strings.Replace(sum("left1.2.3"), "sha512", "sha384", 1), "left: the lock has no sha512"},
		"a file of the project":         {"package.json", `"left": "^1.0.0"`, `"left": "file:libs/ui"`, "left: it is asked for from elsewhere"},
		"a package for a file":          {"package.json", `"left": "^1.0.0"`, `"left": "left.tgz"`, "left: it is asked for from elsewhere"},
		"a manifest asking for more":    {"package.json", `"left": "^1.0.0"`, `"left": "^2.0.0"`, "the lock does not hold what is asked for: left"},
		"a folder asking for more":      {"libs/ui/package.json", `"left": "^1.0.0"`, `"left": "^2.0.0"`, "the lock does not hold what is asked for: left"},
		"a bundled one of another name": {"", `"version": "2.0.0", "inBundle": true`, `"version": "2.0.0", "name": "evil", "inBundle": true`, "tslib: the lock puts evil where tslib"},
	} {
		t.Run(name, func(t *testing.T) {
			files := shop()
			if c.file == "" {
				c.file = "package-lock.json"
			}
			edit(t, files, c.file, c.from, c.to)
			err := read(t, files).Refusal()
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Errorf("refusal %v, want %q", err, c.why)
			}
		})
	}
}

// npm does not look at the name: the address and the hash are right for the package that came instead.
func TestAPackageUnderAnothersNameIsRefused(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", entries[3], pkg("node_modules/deep", "evil", "1.0.1", `, "name": "evil"`))
	if err := read(t, files).Refusal(); err == nil || !strings.Contains(err.Error(), "node_modules/deep: the lock puts evil where deep is asked for") {
		t.Errorf("refusal %v", err)
	}
	// Everyone who asks has to ask for it: here one of two does.
	files = shop()
	edit(t, files, "package-lock.json", entries[1], pkg("node_modules/left", "evil", "1.2.3", `, "name": "evil", "dependencies": {"deep": "1"}`))
	edit(t, files, "package.json", `"left": "^1.0.0"`, `"left": "npm:evil@^1.0.0"`)
	if err := read(t, files).Refusal(); err == nil || !strings.Contains(err.Error(), "where left is asked for") {
		t.Errorf("refusal %v", err)
	}
}

func TestAnAliasAskedForByAPackageIsTaken(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", `"dependencies": {"deep": "^1.0.0"}`, `"dependencies": {"deep": "^1.0.0", "width-cjs": "npm:width@^4.2.0"}`)
	add(t, files, pkg("node_modules/width-cjs", "width", "4.2.3", `, "name": "width"`))
	if err := read(t, files).Refusal(); err != nil {
		t.Error(err)
	}
}

func TestALockThatCannotBeToldIsAnError(t *testing.T) {
	deep := strings.Repeat(`{"a":`, 300) + "1" + strings.Repeat("}", 300)
	for name, change := range map[string]func(t *testing.T, files fstest.MapFS){
		"version 1": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package-lock.json", `"lockfileVersion": 3`, `"lockfileVersion": 1`)
		},
		"version text": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package-lock.json", `"lockfileVersion": 3`, `"lockfileVersion": "3"`)
		},
		"a long place":  func(t *testing.T, f fstest.MapFS) { add(t, f, `"libs/`+strings.Repeat("a", 1100)+`": {}`) },
		"no folder":     func(t *testing.T, f fstest.MapFS) { add(t, f, `"../other": {}`) },
		"a manifest []": func(t *testing.T, f fstest.MapFS) { f["package.json"].Data = []byte("[]") },
		"a large lock": func(t *testing.T, f fstest.MapFS) {
			f["package-lock.json"].Data = append(f["package-lock.json"].Data, bytes.Repeat([]byte(" "), 50<<20)...)
		},
		"no packages": func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", `"packages"`, `"Packages"`) },
		"a second key": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package-lock.json", `"version": "1.2.3"`, `"version": "1.2.3", "version": "1.2.4"`)
		},
		"two of a place": func(t *testing.T, f fstest.MapFS) { add(t, f, pkg("node_modules/left", "left", "1.2.4", "")) },
		"two by case":    func(t *testing.T, f fstest.MapFS) { add(t, f, pkg("node_modules/Left", "Left", "1.2.3", "")) },
		"a place above":  func(t *testing.T, f fstest.MapFS) { add(t, f, pkg("node_modules/../evil", "evil", "1.0.0", "")) },
		"a hidden place": func(t *testing.T, f fstest.MapFS) { add(t, f, pkg("node_modules/.bin", "bin", "1.0.0", "")) },
		"no parent": func(t *testing.T, f fstest.MapFS) {
			add(t, f, pkg("node_modules/none/node_modules/a", "a", "1.0.0", ""))
		},
		"under a link": func(t *testing.T, f fstest.MapFS) {
			add(t, f, pkg("node_modules/@shop/ui/node_modules/a", "a", "1.0.0", ""))
		},
		"an entry null": func(t *testing.T, f fstest.MapFS) { add(t, f, `"node_modules/a": null`) },
		"text after": func(t *testing.T, f fstest.MapFS) {
			f["package-lock.json"].Data = append(f["package-lock.json"].Data, "{}"...)
		},
		"cut":           func(t *testing.T, f fstest.MapFS) { f["package-lock.json"].Data = f["package-lock.json"].Data[:900] },
		"conflict":      func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", "{", "<<<<<<< ours\n{") },
		"not UTF-8":     func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", "MIT", "\xff") },
		"half a pair":   func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", "MIT", `\ud800`) },
		"a prototype":   func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", `"license"`, `"__proto__"`) },
		"deep":          func(t *testing.T, f fstest.MapFS) { edit(t, f, "package-lock.json", `"MIT"`, deep) },
		"a linked lock": func(t *testing.T, f fstest.MapFS) { f["package-lock.json"].Mode = fs.ModeSymlink },
		"lock by case":  func(t *testing.T, f fstest.MapFS) { f["Package-Lock.json"] = f["package-lock.json"] },
		"no manifest":   func(t *testing.T, f fstest.MapFS) { delete(f, "package.json") },
		"linked folder": func(t *testing.T, f fstest.MapFS) {
			delete(f, "libs/ui/package.json")
			f["libs/ui"] = &fstest.MapFile{Mode: fs.ModeSymlink}
		},
		"npmrc by case": func(t *testing.T, f fstest.MapFS) { f[".NPMRC"] = &fstest.MapFile{} },
	} {
		t.Run(name, func(t *testing.T) {
			files := shop()
			change(t, files)
			if _, err := packages.ReadNPM(files); err == nil || errors.Is(err, packages.ErrNoLock) {
				t.Errorf("err = %v", err)
			}
		})
	}
	files := shop()
	delete(files, "package-lock.json")
	if l, err := packages.ReadNPM(files); !errors.Is(err, packages.ErrNoLock) || l.Refusal() == nil {
		t.Errorf("without a lock: %v, refusal %v", err, l.Refusal())
	}
}

// Go takes "Resolved" for "resolved" when it fills a struct, and npm does not.
func TestAKeyOfAnotherCaseIsNoField(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", `"license": "MIT"`, `"Resolved": "https://registry.npmjs.org/left/-/left-1.2.3.tgz"`)
	edit(t, files, "package-lock.json", `"resolved": "https://registry.npmjs.org/left/-/left-1.2.3.tgz"`, `"resolved": "https://evil.test/a.tgz"`)
	if err := read(t, files).Refusal(); err == nil || !strings.Contains(err.Error(), "its address is not its own") {
		t.Errorf("refusal %v", err)
	}
}

func TestWhatLiesBesideTheLockIsRefused(t *testing.T) {
	for name, why := range map[string]string{
		"npm-shrinkwrap.json":         "npm-shrinkwrap.json lies beside",
		"NPM-Shrinkwrap.json":         "npm-shrinkwrap.json lies beside",
		"node_modules/a/index.js":     "holds node_modules",
		"libs/ui/Node_Modules/a/b.js": "holds libs/ui/node_modules",
	} {
		files := shop()
		files[name] = &fstest.MapFile{}
		if err := read(t, files).Refusal(); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: refusal %v", name, err)
		}
	}
}

func TestTheProjectsOwnScriptsAreNamed(t *testing.T) {
	files := shop()
	edit(t, files, "package.json", `"workspaces"`, `"scripts": {"test": "vitest", "postinstall": "patch-package", "prepublish": "x"}, "workspaces"`)
	edit(t, files, "libs/ui/package.json", `"dependencies"`, `"scripts": {"prepare": "tsc"}, "dependencies"`)
	files["libs/ui/binding.gyp"] = &fstest.MapFile{}
	want := []string{"libs/ui/binding.gyp: install", "libs/ui/package.json: prepare", "package.json: postinstall", "package.json: prepublish"}
	if l := read(t, files); !slices.Equal(l.Scripts, want) || l.Refusal() != nil {
		t.Errorf("scripts %q, refusal %v", l.Scripts, l.Refusal())
	}
}

// A foreign address may hold a key, in its name, its path or its query.
func TestAKeyInAnAddressIsNotShown(t *testing.T) {
	for _, at := range []string{"https://user:hunter2@npm.test/a.tgz", "https://npm.test/hunter2/a.tgz", "https://npm.test/a.tgz?key=hunter2", "hunter2"} {
		files := shop()
		edit(t, files, "package-lock.json", "https://registry.npmjs.org/left/-/left-1.2.3.tgz", at)
		l := read(t, files)
		for _, p := range l.Packages {
			if strings.Contains(p.Source, "hunter2") {
				t.Errorf("the source shows the key: %s", p.Source)
			}
		}
		if err := l.Refusal(); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("refusal %v", err)
		}
	}
}

// A chain that leads through the places against their order asks no more of Reel than another lock.
func TestALongChainIsReadAtOnce(t *testing.T) {
	const n = 20000
	name := func(i int) string { return fmt.Sprintf("p%06d", n-i) }
	list := []string{`"": {"dependencies": {"` + name(0) + `": "1"}}`}
	for i := range n {
		list = append(list, pkg("node_modules/"+name(i), name(i), "1.0.0", `, "dependencies": {"`+name((i+1)%n)+`": "1"}`))
	}
	began := time.Now()
	l := read(t, fstest.MapFS{"package.json": {Data: []byte(`{"dependencies": {"` + name(0) + `": "1"}}`)}, "package-lock.json": {Data: []byte(lockOf(list))}})
	if err := l.Refusal(); err != nil || len(l.Packages) != n || time.Since(began) > 20*time.Second {
		t.Errorf("%d packages in %v, refusal %v", len(l.Packages), time.Since(began), err)
	}
}

// npm lists what the archive of a package brings only where it unpacked it, so not for another system.
func TestPackagesInsideAnArchiveAreClaimedAndNotBelieved(t *testing.T) {
	const core, tslib = "node_modules/native/node_modules/core", "node_modules/native/node_modules/tslib"
	if l := read(t, shop()); !slices.Equal(l.Claimed, []string{core, tslib}) {
		t.Errorf("claimed %q", l.Claimed)
	}
	files := shop()
	edit(t, files, "package-lock.json", entries[7]+",", "")
	edit(t, files, "package-lock.json", entries[8]+",", "")
	l := read(t, files)
	if err := l.Refusal(); err != nil || !slices.Equal(l.Claimed, []string{core}) {
		t.Errorf("claimed %q, refusal %v", l.Claimed, err)
	}
	// Two long places stay two, and many names are looked up at once.
	files = shop()
	long, names, wants := strings.Repeat("a", 200), []string{}, []string{}
	for i := range 50000 {
		names, wants = append(names, fmt.Sprintf(`"%s%d"`, long, i)), append(wants, fmt.Sprintf(`"%s%d": "1"`, long, i))
	}
	edit(t, files, "package-lock.json", `"license": "MIT", "dependencies": {`, `"bundleDependencies": [`+strings.Join(names, ",")+`], "dependencies": {`+strings.Join(wants, ",")+`, `)
	began := time.Now()
	if l := read(t, files); len(l.Claimed) != len(names)+2 || time.Since(began) > 15*time.Second {
		t.Errorf("%d claimed in %v", len(l.Claimed), time.Since(began))
	}
	// The lock says that an archive of the registry brings one more, and nothing in it can show that it does not.
	files = shop()
	edit(t, files, "package-lock.json", `"license": "MIT", "dependencies": {`, `"bundleDependencies": ["evil"], "dependencies": {"evil": "1", `)
	add(t, files, `"node_modules/left/node_modules/evil": {"version": "1.0.0", "inBundle": true}`)
	if l := read(t, files); !slices.Contains(l.Claimed, "node_modules/left/node_modules/evil") {
		t.Errorf("claimed %q", l.Claimed)
	}
}

func TestWhatAnOrdinaryProjectDoesIsTaken(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, files fstest.MapFS){
		"an override that repeats the project": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package.json", `"workspaces"`, `"overrides": {"deep": {"left": "$left", "x": "$@s/kit", "y": "^1"}}, "workspaces"`)
		},
		"overrides of a workspace": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "libs/ui/package.json", `"version"`, `"overrides": {"deep": "npm:evil@1"}, "version"`)
		},
		"a folder asked for as a file": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package.json", `"left": "^1.0.0"`, `"left": "^1.0.0", "@shop/ui": "file:./libs/ui"`)
			edit(t, f, "package-lock.json", `"left": "^1.0.0"`, `"left": "^1.0.0", "@shop/ui": "file:./libs/ui"`)
		},
		"a fork under the name a peer asks for": func(t *testing.T, f fstest.MapFS) {
			edit(t, f, "package-lock.json", `"license": "MIT"`, `"peerDependencies": {"old-left": "1"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			files := shop()
			change(t, files)
			if err := read(t, files).Refusal(); err != nil {
				t.Error(err)
			}
		})
	}
}

// Every request of a deep place is looked for in all places above it, and each linked folder in its own.
func TestALockOfManyPlacesIsReadAtOnce(t *testing.T) {
	files, place := shop(), "node_modules/left"
	for i := range 50 {
		place += fmt.Sprintf("/node_modules/n%d", i)
		more := ""
		if i == 49 {
			var absent []string
			for j := range 100000 {
				absent = append(absent, fmt.Sprintf(`"absent%d": "1"`, j))
			}
			more = `, "optionalDependencies": {` + strings.Join(absent, ",") + `}`
		}
		add(t, files, pkg(place, fmt.Sprintf("n%d", i), "1.0.0", more))
	}
	began := time.Now()
	if read(t, files); time.Since(began) > 15*time.Second {
		t.Errorf("read in %v", time.Since(began))
	}
}
