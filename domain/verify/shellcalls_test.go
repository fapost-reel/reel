package verify_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's verify-shell-library, and one for each thing that hides who calls a function.

const sharedLib = "# shared helpers\nSHARED_GLOBAL=1\n\nfa() {\n  printf 'a\\n'\n}\n\nfb() {\n  printf 'b\\n'\n}\n\n# one-line function\nfc() { printf 'c\\n'; }\n"

const libName = "lib/shared.sh"

// libraryFiles are a shared library, two scripts that call it and one that calls a caller.
func libraryFiles() map[string]string {
	out := map[string]string{
		libName: sharedLib, "lib/one.sh": "#!/usr/bin/env bash\nuse_a() {\n  fa\n}\n", "lib/two.sh": "#!/usr/bin/env bash\nuse_b() {\n  fb\n}\n",
		"lib/three.sh": "#!/usr/bin/env bash\nuse_one() {\n  use_a\n}\n",
	}
	for _, name := range []string{"one", "two", "three"} {
		out["tests/"+name+".t.sh"] = "test_x() { :; }\n"
	}
	return out
}

// edited is the library with a line more in the body of the function.
func edited(lib, name string) string {
	return strings.Replace(lib, name+"() {", name+"() {\n  : edited", 1)
}

// How the suite answers a change: narrowed to the tests found, those and the full set left to CI,
// the full set alone, or nothing to run.
const (
	narrowed = iota
	left
	full
	none
)

// unloaded is a tree one of whose files the snapshot did not load.
type unloaded struct {
	*project
	name string
}

func (u unloaded) Read(name string) ([]byte, error) {
	if name == u.name {
		return nil, errors.New("not loaded")
	}
	return u.project.Read(name)
}

func TestALibraryNarrowsByFunction(t *testing.T) {
	t.Parallel()
	const suite = testsLine + "pass (scope: "
	colons := strings.ReplaceAll(sharedLib, "fb()", "log::info()")
	editFa, editFb := edited(sharedLib, "fa"), edited(sharedLib, "fb")
	// with adds to both versions of the library.
	type change struct {
		both map[string]string
		// tree is what the change makes of the files.
		tree map[string]string
		kind int
		ran  string
	}
	in := func(lib string) map[string]string { return map[string]string{libName: lib} }
	calls := func(extra string) change {
		return change{both: map[string]string{"lib/more.sh": extra}, tree: in(editFb), kind: left, ran: "two::"}
	}
	outer := func(extra, name string) change {
		return change{both: in(sharedLib + extra), tree: in(edited(sharedLib+extra, name)), kind: left, ran: "two::"}
	}
	for name, c := range map[string]change{
		"a function reaches its caller":     {tree: in(editFb), ran: "two::"},
		"and the caller of that":            {tree: in(editFa), ran: "one:: three::"},
		"a one-line function before it":     {both: map[string]string{"lib/one.sh": "nop() { :; }\nuse_a() {\n  fa\n}\n"}, tree: in(editFa), ran: "one:: three::"},
		"a comment alone":                   {tree: in(strings.Replace(sharedLib, "# one-line function", "# a one-line function", 1)), kind: none},
		"a comment and a blank in a body":   {tree: in(strings.Replace(sharedLib, "fb() {", "fb() {\n\n  # why", 1)), kind: none},
		"a function nobody calls":           {tree: in(strings.Replace(sharedLib, "fc() { printf", "fc() { : edited; printf", 1)), kind: full},
		"a global":                          {tree: in(strings.Replace(sharedLib, "SHARED_GLOBAL=1", "SHARED_GLOBAL=2", 1)), kind: full},
		"a new function":                    {tree: in(sharedLib + "\nfd() { :; }\n"), kind: full},
		"a removed function":                {tree: in(strings.Replace(sharedLib, "fb() {\n  printf 'b\\n'\n}\n", "", 1)), kind: full},
		"a new file":                        {tree: map[string]string{"lib/fresh.sh": "fz() { :; }\n"}, kind: full},
		"the interpreter":                   {both: in("#!/bin/sh\n" + sharedLib), tree: in("#!/bin/bash\n" + sharedLib), kind: full},
		"a function that moved past a call": {both: in(sharedLib + "fc\n"), tree: in(strings.Replace(sharedLib, "fc() { printf 'c\\n'; }\n", "", 1) + "fc\nfc() { printf 'c\\n'; }\n"), kind: full},
		"a function named twice":            {both: in(sharedLib + "fb() { :; }\n"), tree: in(edited(sharedLib+"fb() { :; }\n", "fb")), kind: full},
		"a function that is not closed":     {both: in(sharedLib + "fd() {\n  :\n  }\n"), tree: in(edited(sharedLib+"fd() {\n  :\n  }\n", "fb")), kind: full},
		"a function inside another":         {both: in(sharedLib + "fd() {\n  fe() { :; }\n}\n"), tree: in(edited(sharedLib+"fd() {\n  fe() { :; }\n}\n", "fb")), kind: full},
		"a function written another way":    {both: in(sharedLib + "fd ()\n{\n  :\n}\n"), tree: in(edited(sharedLib+"fd ()\n{\n  :\n}\n", "fb")), kind: full},
		"the word function":                 {both: map[string]string{libName: sharedLib + "function fd {\n  :\n}\n", "lib/two.sh": "fd\n"}, tree: in(sharedLib + "function fd {\n  : edited\n}\n"), ran: "two::"},
		"a comment in a here document":      {both: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  cat <<X\n# one\nX", 1)), tree: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  cat <<X\n# two\nX", 1)), ran: "two::"},
		"a comment in a string":             {both: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  x='\n# one\n'", 1)), tree: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  x='\n# two\n'", 1)), ran: "two::"},
		"a continued line":                  {both: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  x \\\n# one", 1)), tree: in(strings.Replace(sharedLib, "fb() {", "fb() {\n  x \\\n# two", 1)), ran: "two::"},
		"a caller with no test":             calls("use_c() {\n  fb\n}\n"),
		"a caller with no .sh name":         {both: map[string]string{"bin/entry": "#!/usr/bin/env bash\nfb\n"}, tree: in(editFb), kind: left, ran: "two::"},
		"the map answers for it":            {both: map[string]string{"bin/entry": "#!/usr/bin/env bash\nfb\n", ".ai/verify/shell.map": "bin/entry three::\n"}, tree: in(editFb), ran: "three:: two::"},
		"a test that names it":              {both: map[string]string{"tests/three.t.sh": "test_x() { fb; }\n"}, tree: in(editFb), ran: "three:: two::"},
		"only a test names it":              {both: map[string]string{"tests/one.t.sh": "test_x() { fc; }\n"}, tree: in(strings.Replace(sharedLib, "printf 'c", "printf 'd", 1)), kind: left, ran: "one::"},
		"a helper of the tests":             {both: map[string]string{"tests/helper.sh": "help() {\n  fb\n}\n"}, tree: in(editFb), kind: left, ran: "two::"},
		"a comment that names it":           {both: map[string]string{"lib/more.sh": "#!/bin/sh\n# run fb and \"$f\" by eval\n"}, tree: in(editFb), ran: "two::"},
		"the library runs it itself":        outer("fb\n", "fb"),
		"the library runs a variable":       outer("run() {\n  \"$@\"\n}\n", "fb"),
		"the library runs a named variable": outer("run() {\n  x=1; $cmd\n}\n", "fb"),
		"the library has eval":              outer("run() {\n  eval \"$1\"\n}\n", "fb"),
		"a name built from its start":       calls("go() {\n  f$1\n}\n"),
		"a name built from its end":         calls("go() {\n  \"${x}b\"\n}\n"),
		"a quoted variable and an end":      calls("go() {\n  \"$x\"b\n}\n"),
		"a name with a colon from its start": {both: map[string]string{libName: colons, "lib/two.sh": "log::info\n", "lib/more.sh": "go() {\n  log::$1\n}\n"},
			tree: in(edited(colons, "log::info")), kind: left, ran: "two::"},
		"a name with a colon from its end": {both: map[string]string{libName: colons, "lib/two.sh": "log::info\n", "lib/more.sh": "go() {\n  \"${x}::info\"\n}\n"},
			tree: in(edited(colons, "log::info")), kind: left, ran: "two::"},
		"the library runs a variable with a setting":        outer("run() {\n  LC_ALL=C \"$@\"\n}\n", "fb"),
		"the library runs a variable after elif":            outer("run() {\n  if :; then :; elif \"$@\"; then :; fi\n}\n", "fb"),
		"the library runs what a variable names":            outer("run() {\n  \"${!x}\"\n}\n", "fb"),
		"a file sourced by a variable in a condition":       calls("if ! . \"$LIB\"; then exit 1; fi\n"),
		"a caller that sh runs with an option":              {both: map[string]string{"bin/entry": "#!/bin/sh -e\nfb\n"}, tree: in(editFb), kind: left, ran: "two::"},
		"a caller of another shell":                         {both: map[string]string{"lib/entry.bash": "fb\n"}, tree: in(editFb), kind: left, ran: "two::"},
		"a file sourced by a variable, its errors hidden":   calls(". \"$LIB\" 2>/dev/null || true\n"),
		"a file sourced by a variable, its output hidden":   calls("source \"$LIB\" >/dev/null\n"),
		"a file sourced by a folder and a variable":         calls(". \"$DIR/$name\"\n"),
		"files sourced by a pattern":                        calls(". \"$DIR\"/*.sh\n"),
		"the library runs a variable with a quoted setting": outer("run() {\n  IFS=' ' \"$@\"\n}\n", "fb"),
		"the library runs a variable in backticks":          outer("run() {\n  x=`$cmd`\n}\n", "fb"),
		"the library hands a variable to a shell":           outer("run() {\n  bash -c \"$1\"\n}\n", "fb"),
		"another script runs what it is given":              calls(". lib/shared.sh\n\"$1\"\n"),
		"files sourced by their names":                      {both: map[string]string{"lib/more.sh": ". \"$DIR\"/one.sh 2>/dev/null\n. \"${DIR}/two.sh\"; source lib/three.sh || true\n. ./one.sh \"$x\"\n"}, tree: in(editFb), ran: "two::"},
		"a name built from another start":                   {both: map[string]string{"lib/more.sh": "go() {\n  cmd_$1\n}\n"}, tree: in(editFb), ran: "two::"},
		"a file sourced by a variable":                      calls(". \"$LIB\"\n"),
		"a file sourced by the name":                        {both: map[string]string{"lib/more.sh": ". \"$(dirname \"$0\")/shared.sh\"\nsource ${0%/*}/one.sh || exit 1\n"}, tree: in(editFb), ran: "two::"},
		"compgen":                                           calls("compgen -A function\n"),
		"declare":                                           calls("declare -F\n"),
		"typeset":                                           calls("typeset -f\n"),
		"a caller that does not parse":                      {both: map[string]string{"lib/two.sh": "if true; then\n  use_b() {\n    fb\n  }\nfi\n"}, tree: in(editFb), kind: left, ran: "two::"},
	} {
		base := libraryFiles()
		maps.Copy(base, c.both)
		tree := maps.Clone(base)
		maps.Copy(tree, c.tree)
		var changed []string
		for file, text := range tree {
			if base[file] != text {
				changed = append(changed, file)
			}
		}
		p, was := shellProject(tree), shellProject(base)
		report := p.run(t, verify.Request{Profiles: []string{"generic", "shell"}, FullRun: "ci", Changed: changed, Stacks: true, Main: was})
		checkSuite(t, name, p, report, suite, c.kind, c.ran)
	}

	// A text the snapshot did not load is not taken for one that names nothing.
	base := libraryFiles()
	base["lib/more.sh"] = "use_c() {\n  :\n}\n"
	tree := maps.Clone(base)
	tree[libName] = editFb
	p, was := shellProject(tree), shellProject(base)
	p.answer = shellSays(nil)
	req := verify.Request{Profiles: []string{"generic", "shell"}, FullRun: "ci", Changed: []string{libName}, Stacks: true, Main: was, Root: root, Base: "a"}
	report, err := verify.Run(t.Context(), req, unloaded{p, "lib/more.sh"}, p)
	if err != nil {
		t.Fatal(err)
	}
	checkSuite(t, "a text not loaded", p, report, suite, left, "two::")

	// A run begun before goes on as it did.
	p = shellProject(tree)
	report = p.run(t, verify.Request{Profiles: []string{"generic", "shell"}, FullRun: "ci", Changed: []string{libName}, Stacks: true})
	checkSuite(t, "without the mark", p, report, suite, full, "")
}

// checkSuite holds the line of the suite and the filters it ran to the kind of the answer.
func checkSuite(t *testing.T, name string, p *project, report verify.Report, suite string, kind int, ran string) {
	t.Helper()
	var filters []string
	for _, line := range p.ran {
		if filter, ok := strings.CutPrefix(line, "tests/run.sh "); ok {
			filters = append(filters, filter)
		}
	}
	lines := report.Lines()
	got := ""
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "shell: tests ") }); i >= 0 {
		got = lines[i]
	}
	count := "1 filters"
	if n := len(strings.Fields(ran)); n != 1 {
		count = string(rune('0'+n)) + " filters"
	}
	want := map[int]string{
		narrowed: suite + count + ")", left: suite + count + ", full set left to CI)",
		full: testsLine + "skip (scope: not narrowable, full set left to CI)", none: testsLine + "skip (scope: no changed file maps to a test)",
	}
	if got != want[kind] || strings.Join(filters, " ") != ran {
		t.Errorf("%s: ran %q, %q; want %q, %q", name, filters, got, ran, want[kind])
	}
}
