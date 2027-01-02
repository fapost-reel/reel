package packages_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fapost-reel/reel/domain/packages"
)

// sum is a well-formed sha512 that belongs to nothing.
func sum(of string) string {
	b := make([]byte, 64)
	copy(b, of)
	return "sha512-" + base64.StdEncoding.EncodeToString(b)
}

// pkg is an entry as npm writes it; more are its other fields, each with a comma before it.
func pkg(place, name, version, more string) string {
	base := name[strings.LastIndex(name, "/")+1:]
	return `"` + place + `": {"version": "` + version + `", "resolved": "https://registry.npmjs.org/` + name + `/-/` + base + `-` + version +
		`.tgz", "integrity": "` + sum(name+version) + `"` + more + `}`
}

const manifest = `{"name": "shop", "version": "1.0.0", "workspaces": ["libs/*"],
	"dependencies": {"left": "^1.0.0", "@s/kit": "~2.1.0"}, "devDependencies": {"old-left": "npm:left@0.9.0"},
	"optionalDependencies": {"native": "1.0.0"}}`

// entries are the lock of that manifest: a hoisted and a nested package, an alias, one without which the
// project works, one with packages inside its archive, and a workspace.
var entries = []string{
	`"": {"name": "shop", "version": "1.0.0", "workspaces": ["libs/*"], "dependencies": {"left": "^1.0.0", "@s/kit": "~2.1.0"}, "devDependencies": {"old-left": "npm:left@0.9.0"}, "optionalDependencies": {"native": "1.0.0"}}`,
	pkg("node_modules/left", "left", "1.2.3", `, "license": "MIT", "dependencies": {"deep": "^1.0.0"}`),
	pkg("node_modules/@s/kit", "@s/kit", "2.1.4", `, "hasInstallScript": true, "dependencies": {"deep": "^2.0.0", "left": "1"}, "peerDependencies": {"gone": "1"}, "peerDependenciesMeta": {"gone": {"optional": true}}`),
	pkg("node_modules/deep", "deep", "1.0.1", ``),
	pkg("node_modules/@s/kit/node_modules/deep", "deep", "2.0.0", ``),
	pkg("node_modules/old-left", "left", "0.9.0", `, "name": "left", "dev": true`),
	pkg("node_modules/native", "native", "1.0.0", `, "optional": true, "bundleDependencies": ["core"], "dependencies": {"core": "1"}`),
	`"node_modules/native/node_modules/core": {"version": "1.1.0", "inBundle": true, "optional": true, "dependencies": {"tslib": "2"}}`,
	`"node_modules/native/node_modules/tslib": {"version": "2.0.0", "inBundle": true, "optional": true}`,
	`"node_modules/@shop/ui": {"resolved": "libs/ui", "link": true}`,
	`"libs/ui": {"name": "@shop/ui", "version": "0.1.0", "dependencies": {"left": "^1.0.0"}}`,
}

func lockOf(list []string) string {
	return `{"name": "shop", "version": "1.0.0", "lockfileVersion": 3, "requires": true, "packages": {` + strings.Join(list, ",\n") + `}}`
}

// shop is the whole project.
func shop() fstest.MapFS {
	return fstest.MapFS{
		"package.json":         {Data: []byte(manifest)},
		"package-lock.json":    {Data: []byte(lockOf(entries))},
		"libs/ui/package.json": {Data: []byte(`{"name": "@shop/ui", "version": "0.1.0", "dependencies": {"left": "^1.0.0"}}`)},
	}
}

// edit changes one text of a file, which has to be there.
func edit(t *testing.T, files fstest.MapFS, name, from, to string) {
	t.Helper()
	old := string(files[name].Data)
	if !strings.Contains(old, from) {
		t.Fatalf("%s has no %s", name, from)
	}
	files[name] = &fstest.MapFile{Data: []byte(strings.Replace(old, from, to, 1))}
}

func read(t *testing.T, files fstest.MapFS) packages.Lock {
	t.Helper()
	l, err := packages.ReadNPM(files)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// add puts one more entry into the lock.
func add(t *testing.T, files fstest.MapFS, entry string) {
	t.Helper()
	edit(t, files, "package-lock.json", `"packages": {`, `"packages": {`+entry+`,`)
}
