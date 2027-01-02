package packages_test

import (
	"testing"
	"testing/fstest"

	"github.com/fapost-reel/reel/domain/packages"
)

func TestTheSameLockIsNoChange(t *testing.T) {
	files := shop()
	// What only tells about a package, and the project's own version, change with every release.
	edit(t, files, "package-lock.json", `"license": "MIT"`, `"license": "ISC", "deprecated": "use right", "peer": true`)
	edit(t, files, "package-lock.json", `"version": "1.0.0", "lockfileVersion"`, `"version": "1.1.0", "lockfileVersion"`)
	edit(t, files, "package-lock.json", `"": {"name": "shop", "version": "1.0.0"`, `"": {"name": "shop", "version": "1.1.0"`)
	if got := packages.Diff(read(t, shop()), read(t, files)); len(got) != 0 {
		t.Errorf("changes %+v", got)
	}
}

func TestEveryOtherDifferenceIsAChange(t *testing.T) {
	const left = "node_modules/left"
	for name, c := range map[string]struct{ from, to, place string }{
		"version":                  {`"version": "1.2.3"`, `"version": "1.2.4"`, left},
		"address":                  {"https://registry.npmjs.org/left/-/left-1.2.3.tgz", "https://evil.test/a.tgz", left},
		"hash":                     {sum("left1.2.3"), sum("evil"), left},
		"no hash":                  {`, "integrity": "` + sum("left1.2.3") + `"`, ``, left},
		"name":                     {`"license": "MIT"`, `"name": "evil"`, left},
		"script":                   {`"license": "MIT"`, `"hasInstallScript": true`, left},
		"what it asks for":         {`"deep": "^1.0.0"`, `"deep": "^1.0.0", "more": "1"`, left},
		"a program":                {`"license": "MIT"`, `"bin": {"left": "../../evil.js"}`, left},
		"a field nobody knows":     {`"license": "MIT"`, `"evil": 1`, left},
		"where a link leads":       {`"resolved": "libs/ui"`, `"resolved": "libs/other"`, "node_modules/@shop/ui"},
		"a bundled package":        {`"version": "1.1.0"`, `"version": "1.1.1"`, "node_modules/native/node_modules/core"},
		"the part of npm 6":        {`"requires": true`, `"dependencies": {"left": {"version": "6.6.6"}}`, ""},
		"the version of the lock":  {`"lockfileVersion": 3`, `"lockfileVersion": 2`, ""},
		"a field of the lock":      {`"requires": true`, `"overrides": {}`, ""},
		"what the project asks":    {`"~2.1.0"`, `"*"`, ""},
		"a field of the workspace": {`"name": "@shop/ui"`, `"name": "@shop/ui", "bin": "x"`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			files := shop()
			edit(t, files, "package-lock.json", c.from, c.to)
			got := packages.Diff(read(t, shop()), read(t, files))
			if len(got) != 1 {
				t.Fatalf("changes %+v", got)
			}
			if c.place == "" {
				if got[0].Before != nil || got[0].After != nil {
					t.Errorf("change %+v", got[0])
				}
			} else if got[0].Before == nil || got[0].After == nil || got[0].After.Place != c.place {
				t.Errorf("change %+v", got[0])
			}
		})
	}
}

func TestAnAddedAndARemovedPackageAreNamed(t *testing.T) {
	files := shop()
	add(t, files, pkg("node_modules/a", "a", "1.0.0", ""))
	edit(t, files, "package-lock.json", entries[5]+",", "")
	got := packages.Diff(read(t, shop()), read(t, files))
	if len(got) != 2 || got[0].Before != nil || got[0].After.Name != "a" || got[1].After != nil || got[1].Before.Alias != "old-left" {
		t.Errorf("changes %+v", got)
	}
	// A project that had no lock: every package is new.
	if got := packages.Diff(packages.Lock{}, read(t, shop())); len(got) < len(entries)-2 {
		t.Errorf("%d changes", len(got))
	}
}

func TestAPackageMovedToAnotherPlaceIsAChange(t *testing.T) {
	files := shop()
	files["package-lock.json"] = &fstest.MapFile{Data: []byte(lockOf(append(append([]string{}, entries...), pkg("node_modules/left/node_modules/deep", "deep", "1.0.1", ""))))}
	if got := packages.Diff(read(t, shop()), read(t, files)); len(got) != 1 || got[0].After.Place != "node_modules/left/node_modules/deep" {
		t.Errorf("changes %+v", got)
	}
}
