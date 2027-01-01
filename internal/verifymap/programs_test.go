package verifymap

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// starters are the calls that start a program, by package.
var starters = map[string][]string{
	"os/exec": {"Command", "CommandContext"},
	"os":      {"StartProcess"},
	"syscall": {"Exec", "ForkExec", "StartProcess"},
}

// programs are all the places that start a program, "file declaration", each with why it does not
// let a folder a person chose start one: it goes through internal/foldergit; or git only prints
// settings there; or the repository is Reel's own; or it runs in the sandbox or a container; or it
// is not git; or it is a tool of development.
var programs = map[string]string{
	"adapters/builds/local/followed.go RunFollowed":                   "not git: a build of Reel, started by its follower",
	"adapters/builds/local/process.go Run":                            "not git: a build of Reel, started as a child",
	"adapters/container/docker/docker.go Docker.call":                 "not git: docker",
	"adapters/desktop/launchd/launchd.go Agent.call":                  "not git: launchctl",
	"adapters/desktop/macos/folder.go Folders.Choose":                 "not git: the dialog that chooses a folder",
	"adapters/desktop/macos/notice.go Notices.Show":                   "not git: opens Reel's own notice app",
	"adapters/desktop/macos/notice.go Notices.install":                "not git: signs that app",
	"adapters/forge/github/github.go Forge.standsForGitHub":           "not git: ssh, for an alias of the person's own settings",
	"adapters/forge/github/github.go Forge.gh":                        "not git: gh, run from /",
	"adapters/forge/gitlab/gitlab.go Forge.standsFor":                 "not git: ssh, for an alias of the person's own settings",
	"adapters/forge/gitlab/gitlab.go Forge.glab":                      "not git: glab, run from /",
	"adapters/forge/gitlab/gitlabtest/gitlabtest.go Server.tip":       "a tool of development: a forge for tests, on its own repositories",
	"adapters/forge/gitlab/gitlabtest/gitlabtest.go Server.git":       "a tool of development: a forge for tests, on its own repositories",
	"adapters/project/git/attach.go identity":                         "git only prints two settings, which starts no program",
	"adapters/runtime/claude-code/snapshot.go gitProgram":             "not git: xcrun says where git is",
	"adapters/runtime/ship/ship.go Runtime.check":                     "git only checks a name, given as its argument, in no folder",
	"adapters/runtime/ship/ship.go repo.command":                      "Reel's own repository, or in a person's folder the named subcommands that read objects and refs and print settings",
	"adapters/sandbox/seatbelt/docker_darwin.go Sandbox.StartDocker":  "the sandbox, for Docker's client only, from /",
	"adapters/sandbox/seatbelt/sandbox_darwin.go Sandbox.start":       "the sandbox",
	"adapters/sandbox/seatbelt/scripts_darwin.go Scripts.StartScript": "the sandbox",
	"adapters/secrets/keychain/keeper_darwin.go Keeper.tell":          "not git: the Keychain",
	"adapters/secrets/keychain/keychain_darwin.go Store.find":         "not git: the Keychain",
	"adapters/trees/apfs/trees_darwin.go New":                         "not git: xcrun says where git is",
	"adapters/trees/apfs/trees_darwin.go clone":                       "not git: cp",
	"adapters/trees/apfs/trees_darwin.go command":                     "Reel's own repository: a tree no node has been in",
	"cmd/reel-build/main.go command":                                  "a tool of development: builds Reel from its own sources",
	"cmd/reel-demo/demo.go demo.added":                                "a tool of development: repositories the demo makes",
	"cmd/reel/cli.go browserCommand":                                  "not git: osascript",
	"cmd/reel/next.go replace":                                        "not git: Reel starts its own newer build",
	"internal/foldergit/config.go listed":                             "internal/foldergit: git parses a file's bytes, in no repository",
	"internal/foldergit/foldergit.go Folder.Command":                  "internal/foldergit",
	"internal/prepared/prepared.go Copy":                              "a tool of development: copies what tests built",
	"internal/prepared/prepared.go Refresh":                           "a tool of development: a checkout a test built",
}

// Git outside the sandbox reads the settings of the folder it runs in, and those can name programs.
// So a new place that starts a program is looked at before it is let in.
func TestEveryStartOfAProgramIsAccountedFor(t *testing.T) {
	found := map[string]token.Position{}
	files := token.NewFileSet()
	for _, top := range []string{"adapters", "cmd", "domain", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return nil
			}
			// Build constraints are ignored: every system's files are read.
			parsed, err := parser.ParseFile(files, file, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			// The name each package that starts programs has in this file.
			imported := map[string]string{}
			for _, spec := range parsed.Imports {
				at, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if starters[at] == nil {
					continue
				}
				as := path.Base(at)
				if spec.Name != nil {
					as = spec.Name.Name
				}
				if as == "." {
					t.Errorf("%s imports %s with a dot, which hides where a program is started", rel, at)
				}
				imported[as] = at
			}
			for _, decl := range parsed.Decls {
				within := declared(decl)
				ast.Inspect(decl, func(n ast.Node) bool {
					var selected ast.Expr
					literal := false
					switch n := n.(type) {
					case *ast.SelectorExpr:
						selected = n
					case *ast.CompositeLit:
						selected, literal = n.Type, true
					}
					s, ok := selected.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, ok := s.X.(*ast.Ident)
					if !ok {
						return true
					}
					at := imported[pkg.Name]
					if literal && at == "os/exec" && s.Sel.Name == "Cmd" || !literal && slices.Contains(starters[at], s.Sel.Name) {
						found[filepath.ToSlash(rel)+" "+within] = files.Position(n.Pos())
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, place := range slices.Sorted(maps.Keys(found)) {
		if programs[place] == "" {
			t.Errorf("%s starts a program (%s). Git in a folder a person chose is run through internal/foldergit; "+
				"anything else is listed in internal/verifymap/programs_test.go with why no folder can start a program there",
				place, found[place])
		}
	}
	for _, place := range slices.Sorted(maps.Keys(programs)) {
		if _, there := found[place]; !there {
			t.Errorf("%q is listed and starts no program: take it out of the list", place)
		}
	}
}

// declared names a top-level declaration: a function, "Type.method", or the first name of a value.
func declared(decl ast.Decl) string {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil || len(d.Recv.List) == 0 {
			return d.Name.Name
		}
		of := d.Recv.List[0].Type
		if star, ok := of.(*ast.StarExpr); ok {
			of = star.X
		}
		if ident, ok := of.(*ast.Ident); ok {
			return ident.Name + "." + d.Name.Name
		}
		return d.Name.Name
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			if value, ok := spec.(*ast.ValueSpec); ok {
				return value.Names[0].Name
			}
		}
	}
	return ""
}
