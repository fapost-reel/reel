package verify

// The sandbox of this Mac refuses some packages of go, and CI, where their tests are left, may run on
// another system. Reel names the tests that are built for macOS alone, so that whoever merges knows them.

import (
	"bytes"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// macOnly keeps for each of the packages, by its import path, the tests it has for macOS alone.
func (c *checks) macOnly(packages []string) {
	modules := c.modules()
	for _, pkg := range packages {
		dir, ok := moduleDir(modules, pkg)
		if !ok {
			continue
		}
		var tests []string
		for name, link := range c.files {
			if !link && path.Dir(name) == dir && strings.HasSuffix(name, "_test.go") {
				tests = append(tests, c.macTests(dir, path.Base(name))...)
			}
		}
		if len(tests) == 0 {
			continue
		}
		slices.Sort(tests)
		if c.mac == nil {
			c.mac = map[string]string{}
		}
		c.mac[pkg] = strings.Join(slices.Compact(tests), ", ")
	}
}

// macNote is the lines under the results that name those tests, "" when there are none.
func (c *checks) macNote() string {
	var lines []string
	for _, pkg := range slices.Sorted(maps.Keys(c.mac)) {
		lines = append(lines, artifacts.MacOnlyNote+pkg+": "+c.mac[pkg])
	}
	return strings.Join(lines, "\n")
}

// modules are the folders of the go.mod files of the tree by the module each names.
func (c *checks) modules() map[string]string {
	out := map[string]string{}
	for name, link := range c.files {
		if link || path.Base(name) != "go.mod" {
			continue
		}
		content, err := c.tree.Read(name)
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(content), "\n") {
			if words := strings.Fields(line); len(words) > 1 && words[0] == "module" {
				// Of two that name one module, as a copy in test data does, the one nearer to the root.
				module, dir := strings.Trim(words[1], "\"`"), path.Dir(name)
				if was, ok := out[module]; !ok || len(dir) < len(was) {
					out[module] = dir
				}
				break
			}
		}
	}
	return out
}

// moduleDir is the folder of a package, by the longest module path that holds it.
func moduleDir(modules map[string]string, pkg string) (string, bool) {
	for module := pkg; module != "."; module = path.Dir(module) {
		if dir, ok := modules[module]; ok {
			return path.Join(dir, strings.TrimPrefix(pkg, module)), true
		}
	}
	return "", false
}

// macTests are the tests of a file that is built for darwin and not for linux. A file that cannot be
// read or parsed gives none.
func (c *checks) macTests(dir, name string) (out []string) {
	content, err := c.tree.Read(path.Join(dir, name))
	if err != nil {
		return nil
	}
	// By the file's name and its build constraint, as go itself decides.
	built := func(system string) bool {
		return slices.ContainsFunc([]string{"arm64", "amd64"}, func(arch string) bool {
			of := build.Context{GOOS: system, GOARCH: arch, Compiler: "gc", CgoEnabled: true, ReleaseTags: build.Default.ReleaseTags,
				JoinPath: path.Join,
				OpenFile: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(content)), nil }}
			ok, err := of.MatchFile(dir, name)
			return ok && err == nil
		})
	}
	if !built("darwin") || built("linux") {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, content, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	for _, d := range file.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Name.Name == "TestMain" {
			continue
		}
		if rest, is := strings.CutPrefix(f.Name.Name, "Test"); is {
			if first, _ := utf8.DecodeRuneInString(rest); rest == "" || !unicode.IsLower(first) {
				out = append(out, f.Name.Name)
			}
		}
	}
	return out
}
