package packages_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/packages"
)

// record is what npm leaves in the folder: the entries of the lock but the project's own.
func record() string { return lockOf(entries[1:]) }

func TestAFolderThatHoldsTheLock(t *testing.T) {
	l := read(t, shop())
	if differs, absent := l.Installed([]byte(record())); len(differs)+len(absent) != 0 {
		t.Errorf("differs %q, absent %q", differs, absent)
	}
	// A package for another system is not there, and what it brings is not either.
	some := slices.Concat(entries[1:6], entries[9:])
	differs, absent := l.Installed([]byte(lockOf(some)))
	if len(differs) != 0 || !slices.Equal(absent, []string{"node_modules/native", "node_modules/native/node_modules/core", "node_modules/native/node_modules/tslib"}) {
		t.Errorf("differs %q, absent %q", differs, absent)
	}
}

func TestAFolderThatDoesNot(t *testing.T) {
	for name, c := range map[string]struct{ from, to, why string }{
		"another version":     {`"version": "1.2.3"`, `"version": "1.2.2"`, "left: another"},
		"other content":       {sum("left1.2.3"), sum("evil"), "left: another"},
		"content not told":    {`, "integrity": "` + sum("left1.2.3") + `"`, ``, "left: another"},
		"not there":           {entries[1] + ",", ``, "left: not in the folder"},
		"a dev one not there": {entries[5] + ",", ``, "old-left: not in the folder"},
		"one more":            {`"packages": {`, `"packages": {` + pkg("node_modules/evil", "evil", "1.0.0", "") + `,`, "evil: only in the folder"},
		"another link":        {`"resolved": "libs/ui"`, `"resolved": "libs/other"`, "ui: another"},
		"no link":             {`"resolved": "libs/ui", "link": true`, `"version": "0.1.0"`, "ui: another"},
		"an optional one old": {sum("native1.0.0"), sum("evil"), "native: another"},
		"a bundled one came":  {`"version": "1.1.0"`, `"version": "1.1.0", "resolved": "https://registry.npmjs.org/core/-/core-1.1.0.tgz"`, "core: another"},
		"cut short":           {`"packages": {`, `"packages" {`, "cannot be read"},
		"another form":        {`"lockfileVersion": 3`, `"lockfileVersion": 1`, "cannot be read"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(record(), c.from) {
				t.Fatal("nothing to change")
			}
			differs, _ := read(t, shop()).Installed([]byte(strings.Replace(record(), c.from, c.to, 1)))
			if len(differs) == 0 || !strings.Contains(strings.Join(differs, "; "), c.why) {
				t.Errorf("differs %q, want %q", differs, c.why)
			}
		})
	}
}

// The word "optional" in the lock is not believed: the project asks for the package.
func TestALockCannotCallANeededPackageOptional(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", `"license": "MIT"`, `"optional": true`)
	differs, _ := read(t, files).Installed([]byte(strings.Replace(record(), entries[1]+",", "", 1)))
	if !slices.Contains(differs, "node_modules/left: not in the folder") {
		t.Errorf("differs %q", differs)
	}
}

// Neither a package the lock leaves out nor one without a hash, equal on both sides, counts as installed.
func TestWhatTheLockDoesNotSayIsNotInstalled(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", entries[3]+",", "")
	if differs, _ := read(t, files).Installed([]byte(strings.Replace(record(), entries[3]+",", "", 1))); !slices.Contains(differs, "deep: not in the lock") {
		t.Errorf("differs %q", differs)
	}
	hash := `, "integrity": "` + sum("left1.2.3") + `"`
	files = shop()
	edit(t, files, "package-lock.json", hash, "")
	if differs, _ := read(t, files).Installed([]byte(strings.Replace(record(), hash, "", 1))); len(differs) != 1 {
		t.Errorf("differs %q", differs)
	}
	if differs, _ := (packages.Lock{}).Installed([]byte(lockOf(nil))); len(differs) == 0 {
		t.Error("a folder holds a lock that was never read")
	}
}
