// Package verifymap holds .ai/verify/go.map to the imports of the code: the map says which packages a
// narrowed `jig verify` tests, so a rule that falls behind would test too little, or everything. It also
// holds the Makefile's list of the heavy tests, which the map leaves to `make mac`, to the tree.
package verifymap

import (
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

// macTests are the folders of `make mac`: the heavy tests and those Linux does not run.
func macTests(t *testing.T) []string {
	t.Helper()
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?m)^override MAC := ((?:.*\\\n)*.*)$`).FindSubmatch(makefile)
	if list == nil {
		t.Fatal("the Makefile has no list MAC")
	}
	var out []string
	for _, word := range strings.Fields(strings.ReplaceAll(string(list[1]), "\\\n", " ")) {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(word, "./"), "/"))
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
