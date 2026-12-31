// Package verifymap holds .ai/verify/go.map to the imports of the code: the map says which packages a
// narrowed `jig verify` tests, so a rule that falls behind would test too little, or everything. It also
// holds the Makefile's lists of the heavy tests, which the map leaves to `make mac`, to the tree.
package verifymap

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	root    = "../.."
	mapFile = ".ai/verify/go.map"
	// laravel holds the interface's files beside its packages, and those have the last rule.
	laravel = "adapters/delivery/laravel"
	// self is in every rule: a new package falls under the rule of the folder above it, which does not
	// test it, and only this test says so.
	self = "internal/verifymap"
)

// readers are packages whose tests read the files of another they do not import.
var readers = map[string][]string{
	"adapters/delivery/tools/mcp":  {"adapters/delivery/tools"},
	"adapters/runtime":             {"domain/artifacts"},
	"adapters/runtime/claude-code": {"adapters/runtime", "domain/artifacts"},
	"domain/jigformat":             {"adapters/project/git"},
}

// held are the rules of the files that are no package's: the scripts that run the checks, and what
// says how they are run.
var held = []struct {
	file, glob string
	filters    []string
}{
	{"Makefile", "Makefile", []string{"./internal/turn/", "./" + self + "/", "./cmd/reel-build/"}},
	{"scripts/in-turn", "scripts/**", []string{"./internal/turn/", "./" + self + "/"}},
	{".claude/settings.json", ".claude/settings.json", []string{"./internal/turn/", "./" + self + "/"}},
	{".claude/hooks/before-command.sh", ".claude/hooks/**", []string{"./internal/turn/", "./" + self + "/"}},
	{".ai/profiles/reel-go/profile.yaml", ".ai/profiles/**", []string{"./internal/turn/", "./" + self + "/"}},
	{"VERSION", "VERSION", []string{"./internal/buildinfo/", "./" + self + "/"}},
	{"CHANGELOG.md", "CHANGELOG.md", []string{"./internal/buildinfo/", "./" + self + "/"}},
	{"version.go", "version.go", []string{"./internal/buildinfo/", "./" + self + "/"}},
	{".github/workflows/checks.yml", ".github/workflows/**", []string{"./cmd/reel-build/", "./" + self + "/"}},
}

// makeList is the words of a list of the Makefile.
func makeList(t *testing.T, name string) []string {
	t.Helper()
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?m)^override ` + name + ` := ((?:.*\\\n)*.*)$`).FindSubmatch(makefile)
	if list == nil {
		t.Fatal("the Makefile has no list " + name)
	}
	return strings.Fields(strings.ReplaceAll(string(list[1]), "\\\n", " "))
}

// folder is a package of a list of the Makefile as this test names it.
func folder(word string) string {
	return strings.TrimSuffix(strings.TrimPrefix(word, "./"), "/")
}

// macTests are the folders of `make mac`: the heavy tests and those Linux does not run.
func macTests(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, word := range makeList(t, "MAC") {
		out = append(out, folder(word))
	}
	return out
}

type pkg struct {
	files   []string
	imports map[string]bool
	tested  bool
}

// packages reads every package from the tree itself: build constraints are ignored, so that Linux
// and macOS give one answer.
func packages(t *testing.T) map[string]*pkg {
	t.Helper()
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	module := regexp.MustCompile(`(?m)^module (\S+)$`).FindSubmatch(gomod)
	if module == nil {
		t.Fatal("go.mod names no module")
	}
	found := map[string]*pkg{}
	for _, top := range []string{"adapters", "cmd", "domain", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			// What Go itself ignores is no package.
			if d.IsDir() {
				if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return nil
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			p := found[path.Dir(rel)]
			if p == nil {
				p = &pkg{imports: map[string]bool{}}
				found[path.Dir(rel)] = p
			}
			p.files = append(p.files, rel)
			p.tested = p.tested || strings.HasSuffix(name, "_test.go")
			for _, spec := range parsed.Imports {
				imported, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if dir, ok := strings.CutPrefix(imported, string(module[1])+"/"); ok {
					p.imports[dir] = true
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return found
}

type rule struct {
	glob    string
	match   *regexp.Regexp
	filters []string
}

// rules reads the map as Jig does: * and ** both reach across folders, and the first match wins.
func rules(t *testing.T) []rule {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, mapFile))
	if err != nil {
		t.Fatalf("there is no map: %v", err)
	}
	var out []rule
	for line := range strings.Lines(string(raw)) {
		line, _, _ = strings.Cut(line, "#")
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		pattern := strings.ReplaceAll(regexp.QuoteMeta(words[0]), `\*\*`, `.*`)
		pattern = strings.ReplaceAll(pattern, `\*`, `.*`)
		out = append(out, rule{glob: words[0], match: regexp.MustCompile("^" + pattern + "$"), filters: words[1:]})
	}
	return out
}

// wanted are the filters of a package's rule: itself, its direct importers and readers that have
// tests and are not heavy, and this test. Each ends in a slash, or Jig adds every package that depends on it.
func wanted(dir string, all map[string]*pkg, heavy []string) []string {
	out := []string{"./" + dir + "/"}
	for _, other := range slices.Sorted(maps.Keys(all)) {
		p := all[other]
		// The importers left to `make mac`, and cmd/*, are not run. An edit inside one still runs it.
		if other == dir || other == self || !p.tested || strings.HasPrefix(other, "cmd/") || slices.Contains(heavy, other) {
			continue
		}
		if p.imports[dir] || slices.Contains(readers[dir], other) {
			out = append(out, "./"+other+"/")
		}
	}
	if dir != self {
		out = append(out, "./"+self+"/")
	}
	return out
}

func glob(dir string) string {
	if dir == laravel || strings.HasPrefix(dir, laravel+"/") {
		return dir + "/*.go"
	}
	return dir + "/**"
}

func TestTheMapFollowsTheImports(t *testing.T) {
	all, mapped, heavy := packages(t), rules(t), macTests(t)
	first := func(file string) int {
		return slices.IndexFunc(mapped, func(r rule) bool { return r.match.MatchString(file) })
	}
	used := map[int]bool{}
	for _, dir := range slices.Sorted(maps.Keys(all)) {
		want := wanted(dir, all, heavy)
		line := glob(dir) + "  " + strings.Join(want, " ")
		for _, file := range all[dir].files {
			i := first(file)
			if i < 0 {
				t.Errorf("%s has no rule; add to %s:\n%s", file, mapFile, line)
				break
			}
			used[i] = true
			got := slices.Clone(mapped[i].filters)
			slices.Sort(got)
			sorted := slices.Clone(want)
			slices.Sort(sorted)
			if !slices.Equal(got, sorted) {
				t.Errorf("%s: the rule %q of %s names %q; write before it, or in its place:\n%s",
					file, mapped[i].glob, mapFile, mapped[i].filters, line)
				break
			}
		}
	}
	// A change of the map runs this test.
	own := first(mapFile)
	if own < 0 || !slices.Equal(mapped[own].filters, []string{"./" + self + "/"}) {
		t.Errorf("add to %s:\n%s  ./%s/", mapFile, mapFile, self)
	}
	used[own] = true
	for _, h := range held {
		line := h.glob + "  " + strings.Join(h.filters, " ")
		i := first(h.file)
		if i < 0 {
			t.Errorf("%s has no rule; add to %s:\n%s", h.file, mapFile, line)
			continue
		}
		used[i] = true
		got, want := slices.Sorted(slices.Values(mapped[i].filters)), slices.Sorted(slices.Values(h.filters))
		if !slices.Equal(got, want) {
			t.Errorf("%s: the rule %q of %s names %q; write before it, or in its place:\n%s",
				h.file, mapped[i].glob, mapFile, mapped[i].filters, line)
		}
	}
	for i, r := range mapped {
		if !used[i] && r.glob != "**" && !slices.Equal(r.filters, []string{"-"}) {
			t.Errorf("the rule %q of %s matches no package: remove it", r.glob, mapFile)
		}
	}
	// A file outside the packages, a page of the interface too, has the last rule: with none, Jig leaves
	// every test of the whole change to CI.
	for _, file := range []string{laravel + "/resources/js/app.ts", laravel + "/package.json", ".gitignore", "go.mod"} {
		if i := first(file); i != len(mapped)-1 || mapped[i].glob != "**" || !slices.Equal(mapped[i].filters, []string{"./" + self + "/"}) {
			t.Errorf("%s has not the last rule of %s, which is to be:\n**  ./%s/", file, mapFile, self)
		}
	}
	// A change of documents alone is passed by Jig and by Reel without a check, but not of a text that is
	// built into the program.
	for file, unread := range map[string]bool{"README.md": true, ".ai/knowledge/RULES.md": true, ".ai/workspace.yaml": true, "domain/tracker/read-issue.md": false} {
		if i := first(file); i < 0 || slices.Equal(mapped[i].filters, []string{"-"}) != unread {
			t.Errorf("%s: read by no test is to be %v", file, unread)
		}
	}
}

// Linux, and so the check on GitHub, leaves these tests out: `make mac` is what runs them.
func TestTheMacTestsMissNoPackage(t *testing.T) {
	heavy, found := macTests(t), 0
	for dir, p := range packages(t) {
		for _, file := range p.files {
			if !strings.HasSuffix(file, "_test.go") {
				continue
			}
			content, err := os.ReadFile(filepath.Join(root, file))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(file, "_darwin_test.go") && !strings.Contains("\n"+string(content), "\n//go:build darwin") {
				continue
			}
			found++
			if !slices.Contains(heavy, dir) {
				t.Errorf("the tests of %s do not run on GitHub: add ./%s/ to MAC in the Makefile", dir, dir)
				break
			}
		}
	}
	all := packages(t)
	for _, dir := range heavy {
		if p := all[dir]; p == nil || !p.tested {
			t.Errorf("MAC in the Makefile names %s, which has no tests", dir)
		}
	}
	if found == 0 {
		t.Fatal("no test is of macOS alone")
	}
}

// built says whether a build for the system takes the file, the same answer on either system.
func built(t *testing.T, system, file string) bool {
	t.Helper()
	as := build.Default
	as.GOOS, as.GOARCH, as.CgoEnabled = system, "amd64", true
	ok, err := as.MatchFile(filepath.Join(root, path.Dir(file)), path.Base(file))
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func parsed(t *testing.T, file string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, file), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

var testName = regexp.MustCompile(`^(Test|Example|Fuzz)`)

// testsIn are the tests of a file.
func testsIn(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && testName.MatchString(fn.Name.Name) && fn.Name.Name != "TestMain" {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}

// `make mac` leaves to CI what BY_CI names, and of the other packages runs the tests Linux does not.
func TestTheListsOfTheMacHold(t *testing.T) {
	all, heavy := packages(t), macTests(t)
	// onMac are the tests of a package that only a Mac runs, tests all that it declares.
	onMac, tests := map[string][]string{}, map[string][]string{}
	for dir, p := range all {
		for _, file := range p.files {
			if !strings.HasSuffix(file, "_test.go") {
				continue
			}
			names := testsIn(parsed(t, file))
			tests[dir] = append(tests[dir], names...)
			if built(t, "darwin", file) && !built(t, "linux", file) {
				onMac[dir] = append(onMac[dir], names...)
			}
		}
	}
	listed := func(entry, dir, name string) {
		if !slices.Contains(heavy, dir) || !slices.Contains(tests[dir], name) {
			t.Errorf("%s of the Makefile: ./%s/ of MAC has no test %s, so -run would find nothing", entry, dir, name)
		}
	}
	for _, entry := range makeList(t, "MAC_TESTS") {
		pkg, name, _ := strings.Cut(entry, ":")
		listed(entry, folder(pkg), name)
		onMac[folder(pkg)] = append(onMac[folder(pkg)], name)
	}
	for _, entry := range makeList(t, "MAC_READS") {
		words := strings.Split(entry, ":")
		if len(words) != 3 || !slices.Contains(heavy, folder(words[2])) {
			t.Errorf("MAC_READS of the Makefile: %s is not package:test:package of MAC", entry)
			continue
		}
		listed(entry, folder(words[0]), words[1])
	}
	var byCI []string
	for _, word := range makeList(t, "BY_CI") {
		dir := folder(word)
		byCI = append(byCI, dir)
		if !slices.Contains(heavy, dir) {
			t.Errorf("BY_CI names %s, which MAC does not", word)
		}
		if len(onMac[dir]) != 0 {
			t.Errorf("BY_CI names %s, whose tests %s CI does not run", word, onMac[dir])
		}
	}
	for _, dir := range heavy {
		if !slices.Contains(byCI, dir) && len(onMac[dir]) == 0 {
			t.Errorf("./%s/ has no test for the Mac: add it to BY_CI, or its test to MAC_TESTS", dir)
		}
	}
}

// otherWays are the places of the tests Linux builds that skip a test or ask which system it is. A test
// that Linux skips, or takes another way, in a package of MAC has to stand in MAC_TESTS, or neither CI nor
// `make mac` runs it as a Mac does. CI is Ubuntu with git 2.54 or later, node 24, no root and /usr/bin/git.
var otherWays = []struct {
	file, function string
	places         int
	onLinux        bool // Linux skips it, or takes another way
	why            string
}{
	{"cmd/reel/connect_test.go", "TestRealJigReadsAProjectConnectedWithoutIt", 1, true, "no Jig installed"},
	{"adapters/runtime/claude-code/checks_test.go", "TestAPackageRefusedOnTheHomeIsNotAFault", 1, true, "the home of macOS"},
	{"adapters/runtime/claude-code/evidence_test.go", "TestCpFailsOnAFileThatIsGone", 1, true, "another flag of cp"},
	{"adapters/desktop/launchd/launchd_test.go", "TestThePlistIsOneLaunchdReads", 1, true, "no plutil"},
	{"adapters/desktop/macos/notice_test.go", "TestTheProgramOpensOnlyThisMachine", 3, true, "no swiftc"},
	{"adapters/delivery/daemon/loopback_test.go", "foreign", 1, false, "CI's machine is taken to have ::1"},
	{"adapters/forge/forgetest/forgetest.go", "Run", 1, false, "by the forge, not the system"},
	{"adapters/project/git/connect_test.go", "TestAConnectionIsCommittedWithoutTheFoldersHook", 1, false, "CI's git is new enough"},
	{"adapters/project/git/jig_test.go", "runJig", 1, false, "CI has node"},
	{"adapters/runtime/ship/reach_test.go", "hostile", 1, false, "Linux has /usr/bin/git"},
	{"adapters/tasks/jig/unreadable_test.go", "TestAStateWithNoRightToReadSaysSo", 1, false, "CI is not root"},
	{"domain/attach/begin_test.go", "TestTheKitIsJigsOwn", 1, true, "needs Jig's own installation: a short check on a Mac runs it"},
	{"internal/foldergit/foldergit_test.go", "TestAHookNamedInTheSettingsDoesNotRun", 2, false, "CI's git is new enough"},
	{"internal/foldergit/foldergit_test.go", "TestOrdinaryFoldersAreReadAsGitReadsThem", 1, false, "CI's git has reftable"},
	{"internal/verifymap/map_test.go", "built", 1, false, "asks for both systems"},
}

func TestWhatLinuxSkipsIsAccountedFor(t *testing.T) {
	heavy, sweep := macTests(t), makeList(t, "MAC_TESTS")
	type place struct{ file, function string }
	found := map[place]int{}
	for _, p := range packages(t) {
		for _, file := range p.files {
			if !built(t, "linux", file) {
				continue
			}
			f := parsed(t, file)
			// A helper of tests skips through the testing package.
			if !strings.HasSuffix(file, "_test.go") && !slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == `"testing"` }) {
				continue
			}
			for _, d := range f.Decls {
				name := "-"
				if fn, ok := d.(*ast.FuncDecl); ok {
					name = fn.Name.Name
				}
				ast.Inspect(d, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if s, ok := call.Fun.(*ast.SelectorExpr); ok && slices.Contains([]string{"Skip", "Skipf", "SkipNow"}, s.Sel.Name) {
							found[place{file, name}]++
						}
					}
					if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "GOOS" {
						found[place{file, name}]++
					}
					return true
				})
			}
		}
	}
	for _, o := range otherWays {
		at := place{o.file, o.function}
		if found[at] != o.places {
			t.Errorf("%s of %s has %d places that skip or ask for the system, not %d (%s): see otherWays", o.function, o.file, found[at], o.places, o.why)
		}
		delete(found, at)
		dir := path.Dir(o.file)
		if o.onLinux && slices.Contains(heavy, dir) && !slices.Contains(sweep, "./"+dir+"/:"+o.function) {
			t.Errorf("Linux does not run %s as a Mac does: add ./%s/:%s to MAC_TESTS in the Makefile", o.function, dir, o.function)
		}
	}
	for at, n := range found {
		t.Errorf("%s of %s skips or asks for the system in %d places: say in otherWays whether Linux still runs it", at.function, at.file, n)
	}
}

// A test reads more than it imports: `make mac` knows of it from MAC_READS, and of the page not at all.
func TestWhatTheTestsOfTheMacReadIsKnown(t *testing.T) {
	all, heavy, reads := packages(t), macTests(t), makeList(t, "MAC_READS")
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	module := string(regexp.MustCompile(`(?m)^module (\S+)$`).FindSubmatch(gomod)[1])
	builds := 0
	for dir, p := range all {
		for _, file := range p.files {
			if !strings.HasSuffix(file, "_test.go") {
				continue
			}
			f := parsed(t, file)
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var words []string
				for _, arg := range call.Args {
					if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						word, err := strconv.Unquote(lit.Value)
						if err != nil {
							t.Fatal(err)
						}
						words = append(words, word)
					}
				}
				if len(words) < 3 || words[0] != "go" || words[1] != "build" {
					return true
				}
				for _, word := range words[2:] {
					read, ok := strings.CutPrefix(word, module+"/")
					if !ok || read == dir {
						continue
					}
					builds++
					if !slices.ContainsFunc(reads, func(entry string) bool {
						w := strings.Split(entry, ":")
						return len(w) == 3 && folder(w[0]) == dir && folder(w[2]) == read && slices.Contains(testsIn(f), w[1])
					}) {
						t.Errorf("%s builds %s: name its test in MAC_READS in the Makefile", file, read)
					}
				}
				return true
			})
			// internal/turn writes a page of its own for its fixtures.
			if dir != "internal/turn" && slices.Contains(heavy, dir) && built(t, "darwin", file) && !built(t, "linux", file) {
				content, err := os.ReadFile(filepath.Join(root, file))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(content), "resources/js") {
					t.Errorf("%s reads the page's files, which a change of them does not run", file)
				}
			}
		}
	}
	if builds == 0 {
		t.Error("no test builds another package: the guard looks for what is not written that way")
	}
}
