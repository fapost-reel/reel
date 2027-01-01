package startgate_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const root = "../.."

// A new place that starts work in a project must say how a person's yes is asked there. This test lists
// the calls that start a process for a project, or talk with a service as its files say, each with the way
// in; a call that is not listed fails it. internal/verifymap holds the programs themselves to a list.
//
// The ways in: a run that runs (nodes: InsertRun, UpdateRun), Engine.Enter, Engine.Trusted, and for the
// looks of the daemon the project's Trust.Allows.
var starting = []string{"Start", "StartDocker", "StartScript", "Talk", "ReadIssue", "Open", "Run", "Who", "Lend", "Asked", "Places", "Fields", "Send", "Read", "Place",
	// What sends to a forge, or merges there.
	"Merge", "MergeUnchecked", "Update", "Push", "PushReady", "Keep"}

// entries are all the places that make such a call, "file declaration call", with the way in.
var entries = map[string]string{
	"domain/lead/lead.go Leader.step runtime.Start":                                      "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/execution.go attempt.startCLI Sandbox.Start":           "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/checks.go checkRunner.Run Sandbox.Start":               "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/container.go checkRunner.inContainer Containers.Start": "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/evidence.go checkRunner.cp Sandbox.Run":                "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/carry.go attempt.greenKey Sandbox.Run":                 "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/runtime/claude-code/snapshot.go attempt.gitIn Sandbox.Run":                 "a run a yes let run (InsertRun, UpdateRun)",
	"adapters/sandbox/seatbelt/docker_darwin.go Sandbox.StartDocker cmd.Start":           "the client of a container: a run a yes let run (InsertRun, UpdateRun)",
	"cmd/reel-demo/demo.go demo.attempt runtime.Start":                                   "a run of the demo, which says its own yes",
	"domain/lead/discuss.go Leader.converse talker.Talk":                                 "Enter, by each that calls it (Talk, Converse, Discuss, ReadFolder)",
	"adapters/runtime/claude-code/talk.go conversation.start Sandbox.Start":              "Talk, behind Enter",
	"cmd/reel/machine.go starter.Talk leader.Talk":                                       "Enter, in the leader it asks",
	"adapters/delivery/laravel/handlers/runs/issue.go Handler.readOne Issues.ReadIssue":  "Enter",
	"adapters/runtime/claude-code/issue.go Runtime.runIssue Sandbox.Start":               "ReadIssue, behind Enter",
	"domain/lead/board.go Leader.lookAtBoard port.Open":                                  "Enter; the daemon's look passes a project without a yes over (Trust.Allows)",
	"adapters/board/mcp/mcp.go conversation.start Sandbox.Start":                         "Open, behind Enter",
	"domain/lead/merge.go Leader.mergeNow Outbox.Merge":                                  "Enter; the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/merge.go Leader.update Outbox.Update":                                   "Enter; its record writes nothing over a held merge, and a no holds it",
	"domain/lead/connect.go Leader.SendConnection Connector.PushReady":                   "Enter; mayOpen asks Engine.Trusted right before",
	"domain/lead/connect.go Leader.SendConnection Publisher.Open":                        "Enter; mayOpen asks Engine.Trusted right before",
	"domain/lead/teamchange.go Leader.publish Publisher.Keep":                            "Enter; may asks Engine.Trusted right before",
	"domain/lead/teamchange.go Leader.publish Publisher.Push":                            "Enter; may asks Engine.Trusted right before",
	"domain/lead/teamchange.go Leader.publish Publisher.Open":                            "Enter; may asks Engine.Trusted right before",
	"domain/lead/teamchange.go Leader.mergeChange Publisher.MergeUnchecked":              "Enter; a no leaves the change open, and the daemon's look passes such a project over",
	"domain/lead/after.go Leader.startScript Engine.StartScript":                         "Enter; this one only writes the claim",
	"domain/lead/after.go Leader.execute Scripts.StartScript":                            "Enter",
	"adapters/sandbox/seatbelt/scripts_darwin.go Scripts.StartScript cmd.Start":          "StartScript, behind Enter",
	"adapters/delivery/laravel/handlers/runs/start.go Handler.Start Acts.Start":          "InsertRun, behind the act",
	"adapters/delivery/tools/act.go call.startTask Acts.Start":                           "InsertRun, behind the act",
	"domain/lead/channel.go Leader.SendMessage Channel.Place":                            "Enter",
	"domain/lead/channel.go Leader.SendMessage Channel.Send":                             "Enter",
	"domain/lead/channel.go Leader.askAboutMessages Channel.Place":                       "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/channel.go Leader.readAs Channel.Who":                                   "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/channel.go Leader.readAs Channel.Read":                                  "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/channel.go Leader.SaveSlack Channel.Who":                                "nothing of a project: the person's token of Slack, for all of them",
	"domain/lead/incoming.go Leader.hearNames Channel.Place":                             "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/incoming.go Leader.readNames Channel.Read":                              "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/incoming.go Leader.lookForRequests Outbox.Asked":                        "the daemon's look passes a project without a yes over (Trust.Allows)",
	"domain/lead/boardtoken.go Leader.SaveTracker Tracker.Who":                           "allowedTracker asks Engine.Trusted",
	"domain/lead/boardtoken.go Leader.AskTracker Tracker.Who":                            "allowedTracker asks Engine.Trusted",
	"domain/lead/boardtoken.go Leader.askLent Tracker.Lend":                              "allowedTracker asks Engine.Trusted",
	"domain/lead/boardtoken.go Leader.askLent Tracker.Who":                               "allowedTracker asks Engine.Trusted",
	"domain/lead/boardtoken.go Leader.askLent a.Who":                                     "allowedTracker asks Engine.Trusted",
	"domain/lead/boardsetup.go Leader.token Tracker.Lend":                                "chosen asks Engine.Trusted before any step of a setup",
	"domain/lead/boardsetup.go Leader.SetupAccount a.Who":                                "chosen asks Engine.Trusted before any step of a setup",
	"domain/lead/boardsetup.go Leader.SaveSetupTracker a.Who":                            "chosen asks Engine.Trusted before any step of a setup",
	"domain/lead/boardsetup.go Leader.BoardPlaces a.Places":                              "chosen asks Engine.Trusted before any step of a setup",
	"domain/lead/boardsetup.go Leader.BoardFields a.Fields":                              "chosen asks Engine.Trusted before any step of a setup",
	"domain/lead/boardsetup.go Leader.CreatePlace a.Who":                                 "Enter (placing)",
	"adapters/runtime/claude-code/programs.go Runtime.ProgramVersion Sandbox.Run":        "asked by a start once the yes was (domain/lead surroundings), and of This Mac with no project",
	"adapters/trees/apfs/trees_darwin.go Trees.inMain box.Run":                           "nothing of a project: Reel's own git over the checkout, in the sandbox",
	"adapters/sandbox/seatbelt/sandbox_darwin.go Sandbox.start cmd.Start":                "the sandbox itself: whoever calls it is on this list",
	"adapters/sandbox/seatbelt/check_darwin.go Sandbox.Check s.Start":                    "nothing of a project: Reel's own probe of the sandbox",
	"adapters/runtime/ship/ship.go transfer pack.Start":                                  "nothing of a project: git moving objects into Reel's own repository",
	"adapters/runtime/ship/ship.go transfer index.Start":                                 "nothing of a project: git moving objects into Reel's own repository",
	"adapters/trees/apfs/trees_darwin.go transfer pack.Start":                            "nothing of a project: git moving objects into the tree of a run or a conversation",
	"adapters/trees/apfs/trees_darwin.go transfer index.Start":                           "nothing of a project: git moving objects into the tree of a run or a conversation",
	"adapters/forge/github/github.go Forge.gh cmd.Start":                                 "nothing of a project: gh, run from /",
	"adapters/secrets/keychain/keychain_darwin.go Store.find cmd.Start":                  "nothing of a project: the Keychain",
	"adapters/builds/local/process.go Run cmd.Start":                                     "nothing of a project: a build of Reel",
	"adapters/builds/local/followed.go RunFollowed cmd.Start":                            "nothing of a project: a build of Reel",
	"adapters/delivery/laravel/reeltest/reeltest.go Env.Serve server.Start":              "nothing of a project: a server of the tests of the pages",
}

// services narrow the calls that talk with a service, which are common words elsewhere.
var services = map[string][]string{"Who": {"Tracker", "Channel", "a"}, "Lend": {"Tracker"}, "Asked": {"Outbox"}, "Places": {"a"},
	"Fields": {"a"}, "Send": {"Channel"}, "Read": {"Channel"}, "Place": {"Channel"},
	"Merge": {"Outbox"}, "MergeUnchecked": {"Publisher"}, "Update": {"Outbox"}, "Push": {"Publisher"}, "PushReady": {"Connector"}, "Keep": {"Publisher"}}

// receivers narrow Open, which is also how a file or a database is opened.
var receivers = []string{"port", "Board", "Tracker", "tracker", "board", "Publisher"}

// sandboxes narrow Run to the one that starts a program under the limits of a run.
var sandboxes = []string{"Sandbox", "box"}

func declaration(d ast.Decl) string {
	f, ok := d.(*ast.FuncDecl)
	if !ok {
		return "var"
	}
	if f.Recv == nil {
		return f.Name.Name
	}
	kind := f.Recv.List[0].Type
	if s, ok := kind.(*ast.StarExpr); ok {
		kind = s.X
	}
	id, _ := kind.(*ast.Ident)
	return id.Name + "." + f.Name.Name
}

func last(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// walk gives every call of production code to see.
func walk(t *testing.T, see func(file, decl string, call *ast.CallExpr, s *ast.SelectorExpr)) {
	t.Helper()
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
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			parsed, err := parser.ParseFile(files, file, nil, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			for _, decl := range parsed.Decls {
				ast.Inspect(decl, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if s, ok := call.Fun.(*ast.SelectorExpr); ok {
							see(filepath.ToSlash(rel), declaration(decl), call, s)
						}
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
}

// A new place that starts work of a project is looked at before it is let in: it says which way in it
// goes through.
func TestEveryStartOfWorkHasItsWayIn(t *testing.T) {
	found := map[string]bool{}
	walk(t, func(file, decl string, _ *ast.CallExpr, s *ast.SelectorExpr) {
		if !slices.Contains(starting, s.Sel.Name) || s.Sel.Name == "Open" && !slices.Contains(receivers, last(s.X)) ||
			s.Sel.Name == "Run" && !slices.Contains(sandboxes, last(s.X)) ||
			services[s.Sel.Name] != nil && !slices.Contains(services[s.Sel.Name], last(s.X)) {
			return
		}
		found[file+" "+decl+" "+last(s.X)+"."+s.Sel.Name] = true
	})
	for at := range found {
		if entries[at] == "" {
			t.Errorf("%s starts work and says no way in: add it to the list with the way it goes through", at)
		}
	}
	for at := range entries {
		if !found[at] {
			t.Errorf("%s is listed and starts nothing", at)
		}
	}
}
