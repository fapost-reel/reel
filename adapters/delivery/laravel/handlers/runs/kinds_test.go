package runs_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The journal of the page says every kind of record of a run in words (resources/js/journal.ts). The
// kinds are many and built in several ways, so the source is read for each way there is. A way the
// test does not know fails it: a kind it cannot see would reach a person as a record without words.

// sources are the packages that write records: the core, which names a kind, and the adapters, which
// name the type of an executor's event.
var sources = map[string]bool{
	"domain/nodes": false, "domain/external": false, "domain/lead": false,
	"adapters/runtime/claude-code": true, "adapters/runtime/ship": true, "cmd/reel-demo": true,
}

// noKinds are literals of the shape of a kind that are none: names of files and of settings.
var noKinds = strings.Fields(`agreement.json alternatives.md before.md brief.json composer.json design.md discovery.md export.go
	gatekeeper.go git.base_branch git.branch_template git.flow hooks.ready hooks.ship http.who knowledge.json model.go notices.go package.json plan.md pyproject.toml
	ci.time events.lost moves.merged moves.opened moves.started process.yaml roadmap.md spec.md task.md tokens.input tokens.output verification.md verify.full_run worktree.carry`)

// notOfARun are the kinds that are never written under a run, so the journal of a run has none.
var notOfARun = strings.Fields(`autopilot.resumed autopilot.suspended autopilot.switched autopilot.tried board.allowed board.off brief.changed_outside
	conversation.ended conversation.started dialog.ended dialog.started incoming.read incoming.request incoming.told incoming.unread issue.read issue.reading machine.documents_language machine.notices machine.parallel machine.spoken_language machine.trackers place.asked place.dropped place.made project.account
	project.added project.check_access project.check_place project.checks_wait project.conversations
	project.connected project.depth project.disconnected project.git_changed project.home_tools project.models project.git_looked project.parallel project.reach
	project.scripts_allowed project.scripts_off project.tracker_allowed project.trusted project.untrusted pull.watching queue.changed reading.ended reading.started
	queue.prune_failed queue.pruned task.added task.edited task.queued tasks.filed`)

// built are the places that put a kind together from parts that are followed elsewhere here, or
// that write no record of a run.
var built = map[string]string{
	`"executor."+ev.Type`:                    "the types an executor emits, read from the adapters",
	`at+"."+key`:                             "where a value of the board's section stands, in a refusal",
	`c.Kind.word()+"."+string(c.State)`:      "a change of the project's files, of no run",
	`was.Kind.word()+"."+string(c.State)`:    "a change of the project's files, of no run",
	`one.Kind.word()+"."+string(one.State)`:  "a change of the project's files left open by a no, of no run",
	`"hooks."+gate+""+path`:                  "what a person set aside, the choice of a decision",
	`"hooks."+w.Gate+""+w.Path+":"+w.Reason`: "what a person set aside, told to a script",
}

// passed are the places that hand on a type they were given.
var passed = []string{"executors.Event{Type: kind}"}

var kindShape = regexp.MustCompile(`^[a-z]+\.[a-z_]+$`)

// statusOf are the prefixes a status follows, by the type of the status.
var statusOf = map[string]string{"RunStatus": "run.", "NodeStatus": "node.", "AttemptStatus": "attempt.", "ProposalState": "proposal."}

// followed are the prefixes whose second part is read elsewhere here.
var followed = []string{"run.", "node.", "attempt.", "proposal.", "decision."}

// kindsOf reads the files, by their paths from the root of the module, for the kinds they can write,
// and for what of them it cannot follow.
func kindsOf(t *testing.T, files map[string]string) (kinds, unknown []string) {
	t.Helper()
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	constants := map[string]string{}
	for name, text := range files {
		f, err := parser.ParseFile(fset, name, text, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed[name] = f
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, id := range spec.Names {
				if i >= len(spec.Values) {
					break
				}
				if text, ok := literal(spec.Values[i]); ok {
					constants[id.Name] = text
					if of, ok := spec.Type.(*ast.Ident); ok && statusOf[of.Name] != "" {
						kinds = append(kinds, statusOf[of.Name]+text)
					}
				}
			}
			return true
		})
	}
	for name, f := range parsed {
		adapter := sources[filepath.ToSlash(filepath.Dir(name))]
		show := func(n ast.Node) string {
			from, to := fset.Position(n.Pos()).Offset, fset.Position(n.End()).Offset
			return files[name][from:to]
		}
		// value follows a literal or a constant.
		value := func(e ast.Expr) (string, bool) {
			switch v := e.(type) {
			case *ast.Ident:
				text, ok := constants[v.Name]
				return text, ok
			case *ast.SelectorExpr:
				text, ok := constants[v.Sel.Name]
				return text, ok
			}
			return literal(e)
		}
		emitted := func(e ast.Expr, place string) {
			if text, ok := value(e); ok {
				kinds = append(kinds, "executor."+text)
			} else if !slices.Contains(passed, place) {
				unknown = append(unknown, name+": "+place)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.BasicLit:
				if text, ok := literal(v); ok && !adapter && kindShape.MatchString(text) && !slices.Contains(noKinds, text) {
					kinds = append(kinds, text)
				}
			case *ast.BinaryExpr:
				parts := joined(v)
				inside := false
				// A dot at the end of a chain ends a sentence or a name of a file, and builds no kind.
				for i, part := range parts[:len(parts)-1] {
					text, ok := value(part)
					inside = inside || ok && (text == "." && i > 0 || prefix.MatchString(text))
				}
				if !inside {
					return true
				}
				if built[strings.ReplaceAll(show(v), " ", "")] != "" {
					return false
				}
				// A status after its prefix is one of the constants read above.
				if first, ok := value(parts[0]); !ok || len(parts) != 2 || !slices.Contains(followed, first) {
					unknown = append(unknown, name+": "+show(v))
				}
				return false
			case *ast.CompositeLit:
				switch typeName(v.Type) {
				case "Decision":
					for _, el := range v.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok && show(kv.Key) == "Kind" {
							if text, ok := value(kv.Value); ok {
								kinds = append(kinds, "decision."+text)
							} else {
								unknown = append(unknown, name+": Decision{Kind: "+show(kv.Value)+"}")
							}
						}
					}
				case "Event":
					for _, el := range v.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok && adapter && show(kv.Key) == "Type" {
							emitted(kv.Value, show(v.Type)+"{Type: "+show(kv.Value)+"}")
						}
					}
				}
			case *ast.CallExpr:
				if adapter && len(v.Args) == 2 && calls(v.Fun) == "emit" {
					emitted(v.Args[0], show(v))
				}
			}
			return true
		})
	}
	slices.Sort(kinds)
	slices.Sort(unknown)
	return slices.Compact(kinds), unknown
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(lit.Value)
	return text, err == nil
}

// joined are the parts of a chain of additions.
func joined(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(joined(b.X), joined(b.Y)...)
	}
	return []ast.Expr{e}
}

var prefix = regexp.MustCompile(`^[a-z]+\.$`)

func typeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return ""
}

func calls(e ast.Expr) string { return typeName(e) }

func root(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for dir := range sources {
		entries, err := os.ReadDir(filepath.Join("../../../../..", dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if name := e.Name(); e.Type().IsRegular() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				text, err := os.ReadFile(filepath.Join("../../../../..", dir, name))
				if err != nil {
					t.Fatal(err)
				}
				files[dir+"/"+name] = string(text)
			}
		}
	}
	return files
}

// worded are the keys of the table of the page, one to a line.
func worded(t *testing.T) []string {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS("../../resources/js"), "journal.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(text), "\nconst kinds")
	table, _, closed := strings.Cut(table, "\n}\n")
	if !found || !closed {
		t.Fatal("journal.ts has no table of kinds")
	}
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^    '([a-z]+\.[a-z_]+)':`).FindAllStringSubmatch(table, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestEveryKindHasWords(t *testing.T) {
	kinds, unknown := kindsOf(t, root(t))
	if len(unknown) > 0 {
		t.Errorf("a kind built in a way this test does not follow:\n%s", strings.Join(unknown, "\n"))
	}
	rows := worded(t)
	for _, kind := range kinds {
		if !slices.Contains(rows, kind) && !slices.Contains(notOfARun, kind) {
			t.Errorf("the journal has no words for %s", kind)
		}
	}
	for _, kind := range []string{"run.cancelled", "node.created", "attempt.gone", "decision.design_check", "executor.tool", "executor.check", "external.waiting"} {
		if !slices.Contains(kinds, kind) {
			t.Errorf("the source was not read for %s", kind)
		}
	}
}

// A new kind of each family is found, and a new way to build one is not passed over.
func TestAPlantedKindIsFound(t *testing.T) {
	kinds, unknown := kindsOf(t, map[string]string{
		"domain/nodes/planted.go": `package nodes
const PlantedRun RunStatus = "planted"
const plantedDecision = "planted"
const plantedPrefix = "plantedby."
func plant(c *change, name string) {
	c.event(scope, "plant.literal", "")
	c.decide(Decision{Kind: plantedDecision})
	c.decide(Decision{Kind: name})
	c.event(scope, "planted."+name, "")
	c.event(scope, plantedPrefix+name, "")
}`,
		"adapters/runtime/ship/planted.go": `package ship
func plant(s *shipping, name string) {
	s.emit("planted", "")
	s.emit(name, "")
	_ = executors.Event{Type: "planted_too"}
}`,
	})
	if want := []string{"decision.planted", "executor.planted", "executor.planted_too", "plant.literal", "run.planted"}; !slices.Equal(kinds, want) {
		t.Errorf("found %q, want %q", kinds, want)
	}
	if len(unknown) != 4 {
		t.Errorf("not followed: %q", unknown)
	}
}
