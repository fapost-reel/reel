package verifymap

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// jigsNamed are the places of tests that name the scripts of an installed Jig, "file declaration",
// each with why it does not take the program from this repository: the file is one of a project the
// test makes up, or the words are what is read, written or refused.
var jigsNamed = map[string]string{
	"adapters/delivery/acts/connect_test.go jigs":                                                      "the files of a project the test makes up",
	"adapters/delivery/laravel/handlers/connect/connect_test.go TestAnEditedFileGoesOnlyWithItsOwnYes": "the name of a made-up project's file, in what is asked",
	"adapters/delivery/laravel/handlers/connect/connect_test.go jigs":                                  "the files of a project the test makes up",
	"adapters/project/git/attach_test.go TestAFileGitDoesNotHoldIsNotWrittenOver":                      "the files of a project the test makes up",
	"adapters/project/git/attach_test.go TestAnEditedFileIsShownWithWhatItWas":                         "the files of a project the test makes up",
	"adapters/project/git/attach_test.go TestDetachingToAnIgnoredPathIsRefused":                        "the files of a project the test makes up",
	"adapters/project/git/attach_test.go TestTheCommitTakesOnlyWhatTheManifestNames":                   "the files of a project the test makes up",
	"adapters/project/git/attach_test.go TestWhatStandsInAFoldersPlaceIsNotWrittenOver":                "the files of a project the test makes up",
	"adapters/project/git/attach_test.go ownedByJig":                                                   "the files of a project the test makes up",
	"adapters/project/git/connect_test.go TestARefusalLeavesAFolderWithoutJigAsItWas":                  "the files of a project the test makes up",
	"adapters/project/git/connect_test.go neverJig":                                                    "a mention in a made-up project",
	"adapters/project/git/parity_test.go TestResolveGivesWhatJigGives":                                 "a path given to be resolved, not a file that is read",
	"adapters/runtime/claude-code/checks_darwin_test.go libraryInTree":                                 "where the made-up project holds the copy's library",
	"cmd/reel-build/release_test.go TestStableTakesWhatCITagged":                                       "the words of a command that is not run",
	"cmd/reel/attach_test.go TestANoLeavesTheProjectAsItWas":                                           "the names of Jig's files in the project the test installs the copy into",
	"cmd/reel/attach_test.go TestAttachWorkDetachLeavesJigClean":                                       "the names of Jig's files in the project the test installs the copy into",
	"cmd/reel/attach_test.go TestWithoutAPersonNothingIsMade":                                          "the names of Jig's files in the project the test installs the copy into",
	"domain/attach/attach_test.go TestAHookTheManifestDoesNotRecordIsAskedAbout":                       "the files of a project the test makes up",
	"domain/attach/attach_test.go TestAnEditedFileIsAskedAbout":                                        "the files of a project the test makes up",
	"domain/attach/attach_test.go TestAttachingIsRefused":                                              "the files of a project the test makes up",
	"domain/attach/attach_test.go TestAttachingTakesOnlyWhatTheManifestNames":                          "the files of a project the test makes up",
	"domain/attach/attach_test.go codexGroup":                                                          "a hook as it is read and taken out",
	"domain/attach/attach_test.go withJig":                                                             "the files of a project the test makes up",
	"domain/attach/begin_test.go TestATraceOfJigIsRefused":                                             "the files of a project the test makes up",
	"domain/attach/detach_test.go TestDetachingIsRefused":                                              "the files of a project the test makes up",
	"domain/attach/detach_test.go TestWhatTheTeamChangedSinceStays":                                    "the files of a project the test makes up",
	"domain/attach/json_test.go TestAFileThatNamesJigAndCannotBeReadIsRefused":                         "a text to refuse",
	"domain/attach/json_test.go jigGroup":                                                              "a hook as it is read and taken out",
	"domain/jigformat/jigtest/jigtest_test.go TestTheCopyIsTheInstalledJig":                            "the names in the copy's own manifest",
	"domain/jigformat/manifest_test.go TestAManifestReadsAsJigReadsIt":                                 "a manifest to read",
	"domain/jigformat/manifest_test.go manifest":                                                       "a manifest to read",
	"domain/verify/before_test.go TestOnlyTheTestsOfGoAreAskedAgain":                                   "the files of a project the test makes up",
	"domain/verify/evidence_test.go TestAScriptOfTheProject":                                           "what a script of a made-up project is handed",
	"domain/verify/evidence_test.go script":                                                            "the files of a project the test makes up",
	"domain/verify/inert_test.go installedJig":                                                         "the files of a project the test makes up",
	"domain/verify/plan_test.go TestWhatAScriptIsHanded":                                               "the files of a project the test makes up",
	"internal/turn/turn_darwin_test.go TestTheHook":                                                    "a command the hook reads, not one that is run",
	"internal/verifymap/jigcopy_test.go TestTheWaysToNameJigAreFound":                                  "the planted sources",
	"internal/verifymap/jigcopy_test.go namesJig":                                                      "what is looked for",
}

// The repository may stop being developed with Jig, and a test that runs Jig must then run the same:
// it takes it from domain/jigformat/jigtest. So a new place that names Jig's scripts is looked at.
func TestNoTestTakesJigFromThisRepository(t *testing.T) {
	found := map[string]token.Position{}
	files := token.NewFileSet()
	for _, top := range []string{"adapters", "cmd", "domain", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if name == "testdata" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			// Tests, and the packages that only help them.
			helps := strings.HasSuffix(filepath.Base(filepath.Dir(file)), "test")
			if !strings.HasSuffix(name, ".go") || !strings.HasSuffix(name, "_test.go") && !helps {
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
			for within, at := range namesJig(parsed) {
				found[filepath.ToSlash(rel)+" "+within] = files.Position(at)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, place := range slices.Sorted(maps.Keys(found)) {
		if jigsNamed[place] == "" {
			t.Errorf("%s names Jig's scripts (%s). A test takes Jig from domain/jigformat/jigtest; "+
				"what does not run or read this repository's Jig is listed in internal/verifymap/jigcopy_test.go with why",
				place, found[place])
		}
	}
	for _, place := range slices.Sorted(maps.Keys(jigsNamed)) {
		if _, there := found[place]; !there {
			t.Errorf("%q is listed and names no script of Jig: take it out of the list", place)
		}
	}
}

// namesJig is where a file names Jig's scripts, by top-level declaration: in a string, in strings
// added together, in neighbouring arguments of one call, as parts of a path are, or by asking git for
// the files under `.ai`.
func namesJig(file *ast.File) map[string]token.Pos {
	const scripts = ".ai/scripts"
	literal := func(e ast.Expr) (string, bool) {
		l, ok := e.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(l.Value)
		return s, err == nil
	}
	// added is what a chain of + says, with a NUL where a part is not a string.
	var added func(e ast.Expr) string
	added = func(e ast.Expr) string {
		if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
			return added(b.X) + added(b.Y)
		}
		if s, ok := literal(e); ok {
			return s
		}
		return "\x00"
	}
	names := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			s, ok := literal(n)
			return ok && strings.Contains(s, scripts)
		case *ast.BinaryExpr:
			return n.Op == token.ADD && strings.Contains(added(n), scripts)
		case *ast.CallExpr:
			var joined []string
			said := map[string]bool{}
			for _, arg := range n.Args {
				s, ok := literal(arg)
				if !ok {
					s = "\x00"
				}
				joined, said[s] = append(joined, s), true
			}
			return strings.Contains(strings.Join(joined, "/"), scripts) || said["ls-files"] && said[".ai"]
		}
		return false
	}
	found := map[string]token.Pos{}
	for _, decl := range file.Decls {
		// Each value of a block has its own name.
		parts := []ast.Decl{decl}
		if d, ok := decl.(*ast.GenDecl); ok {
			parts = nil
			for _, spec := range d.Specs {
				parts = append(parts, &ast.GenDecl{Specs: []ast.Spec{spec}})
			}
		}
		for _, part := range parts {
			var at token.Pos
			ast.Inspect(part, func(n ast.Node) bool {
				if n != nil && at == token.NoPos && names(n) {
					at = n.Pos()
				}
				return at == token.NoPos
			})
			if at != token.NoPos {
				found[declared(part)] = at
			}
		}
	}
	return found
}

// Each way a test of this repository has taken its Jig is found, and what only a comment says is not.
func TestTheWaysToNameJigAreFound(t *testing.T) {
	const planted = `package p

const (
	other = "a"
	script = "../../.ai/scripts/jig"
)

func absolute() { filepath.Abs("../../.ai/scripts/jig") }

func joined() { filepath.Join(repo, ".ai/scripts/jig") }

func parts() { os.ReadFile(filepath.Join("..", "..", ".ai", "scripts", "lib", "profile.sh")) }

func added() { run(root + "/.ai" + "/scripts/jig") }

func listed() { gitOut(t, here, nil, "ls-files", "-z", "--", ".ai", ".claude") }

type at struct{}

func (at) method() { exec.Command(".ai/scripts/jig") }

// quiet names .ai/scripts/jig in a comment only.
func quiet() {
	filepath.Join(root, ".ai", "config.yaml") // not .ai/scripts
	gitOut(t, here, nil, "ls-files", "--", ".ai/knowledge")
	filepath.Join(copy, "ai", "scripts", script)
}
`
	parsed, err := parser.ParseFile(token.NewFileSet(), "planted.go", planted, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(namesJig(parsed)))
	want := []string{"absolute", "added", "at.method", "joined", "listed", "parts", "script"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
