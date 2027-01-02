package specs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

const commit = "abababababababababababababababababababab"

// leader stands for the leader.
type leader struct {
	read  lead.Specs
	err   error
	asked int
	sent  []lead.RoadmapSet
}

func (l *leader) SendRoadmap(_ context.Context, _ string, s lead.RoadmapSet) (nodes.FileChange, error) {
	l.sent = append(l.sent, s)
	return nodes.FileChange{}, l.err
}

func (l *leader) ReadSpecs(context.Context, string) (lead.Specs, error) {
	l.asked++
	return l.read, l.err
}

func given() lead.Specs {
	return lead.Specs{Commit: commit, Level: reach.Merge, Blocked: map[string]string{"epic": "an open epic holds the roadmap of epic"},
		Unnamed: map[string][]string{"reel": {"stray"}}, Files: []jigformat.SpecFiles{
			{ID: "broken", Spec: []byte("# B\n")},
			{ID: "epic", Spec: []byte("# E\n"), Roadmap: []byte("Epic: epic/e\n## Phase 1\n- [ ] a\n")},
			{ID: "reel", Spec: []byte("# Reel — a tool\n\nSummary: Does <b>things</b>.\n"), Roadmap: []byte("## Phase 0 — Done before\n- [x] Old thing — was done\n" +
				"## Phase 1 — Start\n- [x] `first` — Done thing — was done\n- [ ] `merged` — Merged thing — goal <script>x</script>\n" +
				"- [ ] `going` — Going thing — goal\n- [ ] `filed` — Filed thing — goal (after: Going thing — reason)\n- [ ] Free thing — goal\n- [ ] fog: Far thing — unclear\n" +
				"## Waves\n1. Done thing; Merged thing; Going thing; Free thing\n2. Filed thing\n3. ghost\n")},
		}}
}

func served(t *testing.T, l *leader) (e *reeltest.Env, at string) {
	t.Helper()
	e = reeltest.New(t)
	for id, state := range map[string]string{
		"merged": "status: consolidated\n",
		"going":  "status: active\nbranch: task/going\nbase_commit: abc\n",
		"filed":  "status: active\n",
	} {
		dir := filepath.Join(e.Project.Path, ".ai", "workspace", "tasks", id)
		e.Must(os.MkdirAll(dir, 0o755))
		e.Must(os.WriteFile(filepath.Join(dir, "state"), []byte(state), 0o644))
	}
	d := e.Deps()
	if l != nil {
		d.Specs = l
	} else {
		d.NoSpecs = "Runs need macOS."
	}
	e.Serve(d)
	return e, "/projects/" + e.Project.ID + "/specs/documents"
}

func read(e *reeltest.Env, at string) (out map[string]any) {
	e.Helper()
	res, err := e.Client().Get(e.URL() + at)
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	e.Must(err)
	if res.StatusCode != 200 {
		e.Fatalf("%d %.300s", res.StatusCode, raw)
	}
	e.Must(json.Unmarshal(raw, &out))
	return out
}

// The answer the tests of the page read is the handler's own, but for the handles, which stand here
// for the item's title.
func TestTheAnswerIsWhatThePageReads(t *testing.T) {
	e, at := served(t, &leader{read: given()})
	got := read(e, at)
	b, err := os.ReadFile("../../resources/js/specs.fixture.json")
	e.Must(err)
	var want map[string]any
	e.Must(json.Unmarshal(b, &want))
	for _, spec := range got["specs"].([]any) {
		for _, phase := range spec.(map[string]any)["phases"].([]any) {
			for _, item := range phase.(map[string]any)["items"].([]any) {
				i := item.(map[string]any)
				if h := i["handle"].(string); !strings.HasPrefix(h, "i-") {
					e.Errorf("handle %q", h)
				}
				i["handle"] = "h:" + i["title"].(string)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		out, _ := json.MarshalIndent(got, "", "  ")
		e.Errorf("specs.fixture.json is not what the handler answers:\n%s", out)
	}
}

// One spec that cannot be read hides no other, and what is no text is replaced, not lost.
func TestSpecsThatCannotBeRead(t *testing.T) {
	read1 := lead.Specs{Commit: commit, Files: []jigformat.SpecFiles{
		{ID: "a", Broken: ".ai/specs/a is a link, not a folder."},
		{ID: "b", Spec: []byte("# Caf\xff\n"), Roadmap: []byte("- [ ] \xff one\n")},
		{ID: "c"},
	}}
	e, at := served(t, &leader{read: read1})
	got := read(e, at)["specs"].([]any)
	spec := func(n int) map[string]any { return got[n].(map[string]any) }
	if len(got) != 3 || spec(0)["broken"] != ".ai/specs/a is a link, not a folder." || spec(2)["broken"] != "No spec.md and no roadmap.md." {
		e.Errorf("%v", got)
	}
	if spec(1)["broken"] != "" || spec(1)["title"] != "Caf\uFFFD" || spec(1)["text"] != "# Caf\uFFFD\n" {
		e.Errorf("%v", spec(1))
	}
}

// A live message reads the tasks again over the same main branch: neither git nor the forge.
func TestALiveReadingKeepsTheMainBranch(t *testing.T) {
	l := &leader{read: given()}
	e, at := served(t, l)
	read(e, at+"?live=1")
	read(e, at)
	e.Must(os.RemoveAll(filepath.Join(e.Project.Path, ".ai", "workspace")))
	got := read(e, at+"?live=1")
	if l.asked != 2 || got["commit"] != commit {
		e.Errorf("asked %d times: %v", l.asked, got["commit"])
	}
	for _, phase := range got["specs"].([]any)[2].(map[string]any)["phases"].([]any) {
		for _, item := range phase.(map[string]any)["items"].([]any) {
			if item.(map[string]any)["there"] != false {
				e.Errorf("the tasks were not read anew: %v", item)
			}
		}
	}
}

// A forge that falls silent leaves the reading it gave, said to be old, and a live message does not
// take that word away. What the checkout knows is older than it.
func TestASilentForgeAfterAReading(t *testing.T) {
	l := &leader{read: given()}
	e, at := served(t, l)
	read(e, at)
	l.read = lead.Specs{Commit: "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd", Stale: true, Why: "no network"}
	for _, path := range []string{at, at + "?live=1", at} {
		got := read(e, path)
		if got["stale"] != true || got["why"] != "No network." || got["commit"] != commit || len(got["specs"].([]any)) != 3 {
			e.Errorf("%s: %v %v %v", path, got["stale"], got["why"], got["commit"])
		}
	}
}

// An origin of no forge is said to be that, not a forge that did not answer: what is shown is the
// branch as this Mac has it, never what was fetched before.
func TestAnOriginOfNoForge(t *testing.T) {
	l := &leader{read: given()}
	e, at := served(t, l)
	read(e, at)
	l.read = lead.Specs{Commit: "a", Stale: true, NoForge: true}
	for _, path := range []string{at, at + "?live=1"} {
		got := read(e, path)
		if got["noForge"] != true || got["stale"] != true || got["commit"] != "a" || len(got["specs"].([]any)) != 0 {
			e.Errorf("%s: %v %v %v", path, got["noForge"], got["stale"], got["commit"])
		}
	}
}

// Where the forge never answered, the checkout's branch is read anew each time.
func TestAForgeThatNeverAnswered(t *testing.T) {
	l := &leader{read: lead.Specs{Commit: "a", Stale: true}}
	e, at := served(t, l)
	read(e, at)
	l.read.Commit = "b"
	if got := read(e, at); got["commit"] != "b" {
		e.Errorf("%v", got["commit"])
	}
}

func TestSpecsThatAreNotRead(t *testing.T) {
	e, at := served(t, &leader{err: errors.New("the default branch cannot be had: ship: no origin")})
	if got := read(e, at); got["error"] != "The default branch cannot be had: no origin." {
		e.Errorf("%v", got)
	}
	e, at = served(t, nil)
	if got := read(e, at); got["error"] != "Runs need macOS." {
		e.Errorf("%v", got)
	}
}

// handleOf is the handle of the item of a roadmap whose title is title.
func handleOf(t *testing.T, roadmap []byte, title string) string {
	t.Helper()
	for _, s := range jigformat.ParseRoadmap(roadmap).Count(nil) {
		for _, i := range s.Items {
			if got, _, _ := jigformat.Parts(i.Text); got == title {
				return i.Handle
			}
		}
	}
	t.Fatalf("no item %q", title)
	return ""
}

func itemOf(t *testing.T, got map[string]any, spec int, title string) map[string]any {
	t.Helper()
	for _, phase := range got["specs"].([]any)[spec].(map[string]any)["phases"].([]any) {
		for _, item := range phase.(map[string]any)["items"].([]any) {
			if i := item.(map[string]any); i["title"] == title {
				return i
			}
		}
	}
	t.Fatalf("no item %q", title)
	return nil
}

// An item is sent with the text it was shown as, held by the newest set that keeps it, and its task
// is said to be in the queue only where a task of the set could wait for it.
func TestWhatAnItemIsSentWith(t *testing.T) {
	roadmap := []byte("## Phase 1 — Start\n- [ ] `fresh` — Fresh thing — goal\n- [ ] Free thing — goal\n- [ ] Bad \xff thing\n")
	free := handleOf(t, roadmap, "Free thing")
	// Each set also filed the item that names its task by now: it holds that one no longer.
	filed := handleOf(t, roadmap, "Fresh thing")
	set := func(id, url string, at time.Time, state nodes.ChangeState) nodes.FileChange {
		return nodes.FileChange{ID: id, Kind: nodes.RoadmapEdits, Branch: "task/" + id, State: state, At: at, PullURL: url, PullNumber: 7,
			Edits: []nodes.RoadmapEdit{{Spec: "a", Handle: free, Action: nodes.EditFile, Task: "free-" + id},
				{Spec: "a", Handle: filed, Action: nodes.EditFile, Task: "fresh"}}}
	}
	then := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	l := &leader{read: lead.Specs{Commit: commit, Level: reach.Merge, Unsendable: "the last set of roadmap edits is still under way",
		Files:   []jigformat.SpecFiles{{ID: "a", Spec: []byte("# A\n"), Roadmap: roadmap}},
		Waiting: []nodes.FileChange{set("new", "https://github.com/o/r/pull/7", then.Add(time.Hour), nodes.ChangeWaiting), set("old", "", then, nodes.ChangePushed)},
	}}
	e, at := served(t, l)
	e.Must(e.Engine.FileTasks(e.Ctx, e.Project.ID, []nodes.Filed{{Task: nodes.NewTask{ID: "fresh", Title: "Fresh", Goal: "A goal."}, Priority: 4}}))
	got := read(e, at)
	if got["level"] != string(reach.Merge) || got["unsendable"] != "The last set of roadmap edits is still under way." {
		e.Errorf("%v %v", got["level"], got["unsendable"])
	}
	if h := got["holding"].([]any); len(h) != 2 || h[0] != "new" || h[1] != "old" {
		e.Errorf("holding %v", h)
	}
	held := itemOf(t, got, 0, "Free thing")["held"]
	want := map[string]any{"action": "file", "task": "free-new", "url": "https://github.com/o/r/pull/7", "number": float64(7), "branch": "task/new", "underWay": true}
	if !reflect.DeepEqual(held, want) {
		e.Errorf("held %v", held)
	}
	fresh := itemOf(t, got, 0, "Fresh thing")
	if fresh["held"] != nil || fresh["queued"] != true || fresh["text"] != "`fresh` — Fresh thing — goal" {
		e.Errorf("%v", fresh)
	}
	if itemOf(t, got, 0, "Free thing")["queued"] != false {
		e.Errorf("queued without a task")
	}
	// What is no text cannot be sent back as it was, so it is sent as nothing and offers no edit.
	if bad := itemOf(t, got, 0, "Bad \uFFFD thing"); bad["text"] != "" {
		e.Errorf("%v", bad["text"])
	}
}

// The page is told of the last set of roadmap edits, and of no other kind of change.
func TestTheLastSetIsOnThePage(t *testing.T) {
	e, at := served(t, &leader{read: given()})
	page := func() map[string]any {
		var set map[string]any
		e.Get(strings.TrimSuffix(at, "/documents")).Prop(e, "set", &set)
		return set
	}
	if got := page(); got != nil {
		e.Errorf("%v", got)
	}
	then := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		return tx.InsertFileChange(nodes.FileChange{ID: "s1", Project: e.Project.ID, Kind: nodes.RoadmapEdits, Branch: "task/roadmap-s1", Base: commit,
			BaseBranch: "main", Level: reach.Commit, State: nodes.ChangeKept, Commit: commit, At: then, UpdatedAt: then,
			Files: []nodes.WrittenFile{{Path: ".ai/specs/reel/roadmap.md", Before: []byte("a"), After: []byte("b")}},
			Edits: []nodes.RoadmapEdit{{Spec: "reel", Handle: "i-1", Text: "Free thing", Phase: 1, Action: nodes.EditFile, Task: "free"}}})
	}))
	got := page()
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// The page's tests make their own sets: a renamed field is seen here alone.
	if want := []string{"at", "branch", "changedAt", "command", "edits", "id", "number", "reason", "state", "underWay", "url"}; !slices.Equal(keys, want) {
		e.Errorf("%v", keys)
	}
	edits, _ := got["edits"].([]any)
	if got["state"] != "kept" || got["underWay"] != false || got["command"] != "git merge task/roadmap-s1" || len(edits) != 1 ||
		!reflect.DeepEqual(edits[0], map[string]any{"spec": "reel", "handle": "i-1", "action": "file", "task": "free"}) {
		e.Errorf("%v", got)
	}
}

const sending = `{"spec":"reel","items":[{"handle":"i-1","text":"Free thing — goal","phase":1,"checked":false,"task":"","action":"file",` +
	`"title":"Free thing","id":"free-thing","goal":"Goal.","priority":3,"after":[{"task":"going"}],"linked":""},` +
	`{"handle":"i-2","text":"Filed thing","phase":1,"checked":false,"task":"","action":"link","priority":4,"after":[],"linked":"stray"},` +
	`{"handle":"i-3","text":"` + "`merged` — Merged thing" + `","phase":1,"checked":false,"task":"merged","action":"check"}]}`

func refused(e *reeltest.Env, page reeltest.Page) (errs map[string]string) {
	e.Helper()
	page.Prop(e, "errors", &errs)
	return errs
}

// A set goes out as the person made it, and each refusal comes back under its own key: a refusal
// never looks like a sending.
func TestASendingOfRoadmapEdits(t *testing.T) {
	l := &leader{read: given()}
	e, at := served(t, l)
	from := strings.TrimSuffix(at, "/documents")
	send := func() map[string]string { return refused(e, e.Post(from, from+"/send", sending)) }
	want := lead.RoadmapSet{Spec: "reel", Items: []lead.RoadmapMark{
		{Handle: "i-1", Text: "Free thing — goal", Phase: 1, Action: lead.MarkFile, Priority: 3,
			New: &nodes.NewTask{ID: "free-thing", Title: "Free thing", Goal: "Goal."}, After: []nodes.After{{Task: "going"}}},
		{Handle: "i-2", Text: "Filed thing", Phase: 1, Action: lead.MarkLink, Priority: 4, Linked: "stray"},
		{Handle: "i-3", Text: "`merged` — Merged thing", Phase: 1, Task: "merged", Action: lead.MarkCheck},
	}}
	if got := send(); len(got) != 0 || len(l.sent) != 1 || !reflect.DeepEqual(l.sent[0], want) {
		t.Fatalf("%q %+v", got, l.sent)
	}
	moved := &lead.RoadmapMovedError{Handles: []string{"i-1", "i-3"}}
	for _, c := range []struct {
		err       error
		key, says string
	}{
		{moved, "changed", "i-1\ni-3"},
		{&nodes.ItemsHeldError{Handles: []string{"i-2"}}, "held", "i-2"},
		// Tasks were made, whatever stopped the roadmap: it is said so before anything else.
		{&lead.TasksFiledError{IDs: []string{"free-thing"}, Err: moved}, "filed",
			"The task free-thing is filed and in the queue; the roadmap was not sent: the roadmap changed since it was read: i-1, i-3. Link each to its item to send it again."},
		{fmt.Errorf("%w: Nothing to send: every item is as asked already", nodes.ErrRefused), "roadmap", "Nothing to send: every item is as asked already."},
		{fmt.Errorf("%w: free-thing is taken", nodes.ErrTaskExists), "roadmap", "The task already exists: free-thing is taken."},
		// Folders were made and the queue or the next task failed: it never reads as nothing done.
		{fmt.Errorf("%w, and not in the queue: free-thing. File them again with existing: %w", nodes.ErrTaskSaved, errors.New("disk full")), "saved",
			"The task is saved, and not in the queue: free-thing: disk full."},
		{errors.New("ship: the forge was not reached"), "roadmap", "The forge was not reached."},
	} {
		l.err = c.err
		got := send()
		if len(got) != 1 || got[c.key] != c.says {
			t.Errorf("%v: %q", c.err, got)
		}
	}
	l.err, l.sent = nil, nil
	if got := refused(e, e.Post(from, from+"/send", `{"spec":"reel","items":[]}`)); got["roadmap"] != "Nothing was sent: no edit was given." || l.sent != nil {
		t.Errorf("%q %+v", got, l.sent)
	}
	if page := e.Post(from, "/projects/no/specs/send", `{"spec":"reel","items":[]}`); page.Status != 404 {
		t.Errorf("%d", page.Status)
	}
	e, at = served(t, nil)
	from = strings.TrimSuffix(at, "/documents")
	if got := refused(e, e.Post(from, from+"/send", sending)); got["roadmap"] != "Runs need macOS." {
		t.Errorf("%q", got)
	}
}

// A refusal reaches the page however long it is, however many items it names and however long the edits are: the
// session that carries it is a cookie. A key in it is taken out before the words are cut.
func TestALongRefusalOfASending(t *testing.T) {
	l := &leader{}
	e, at := served(t, l)
	e.CookiesFit()
	from := strings.TrimSuffix(at, "/documents")
	var handles []string
	for i := range 60 {
		handles = append(handles, fmt.Sprintf("i-%040d", i))
	}
	key := "ghp_" + strings.Repeat("a1B2", 9)
	long := errors.New(strings.Repeat("x", 880) + " " + key + strings.Repeat(" y", 3000))
	for name, err := range map[string]error{"changed": &lead.RoadmapMovedError{Handles: handles}, "held": &nodes.ItemsHeldError{Handles: handles},
		"filed": &lead.TasksFiledError{IDs: handles, Err: long}, "roadmap": long} {
		l.err = err
		got := refused(e, e.Post(from, from+"/send", strings.Replace(sending, `"text":"Free thing`, `"text":"`+strings.Repeat("Long thing, ", 400), 1)))
		if got[name] == "" || strings.Contains(got[name], "ghp_") {
			t.Errorf("%s: %q", name, got)
		}
		if name == "changed" || name == "held" {
			for _, h := range strings.Split(got[name], "\n") {
				if !slices.Contains(handles, h) {
					t.Errorf("%s names %q", name, h)
				}
			}
		}
	}
}

// The page says where each specification's last edit of its text went.
func TestTheLastSpecEditIsOnThePage(t *testing.T) {
	e, at := served(t, &leader{read: given()})
	then := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	set := func(id, spec string, at time.Time, state nodes.ChangeState) {
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			return tx.InsertFileChange(nodes.FileChange{ID: id, Project: e.Project.ID, Kind: nodes.SpecEdits, Branch: "task/spec-" + id, Base: commit,
				BaseBranch: "main", Level: reach.PullRequest, State: state, Commit: commit, At: at, UpdatedAt: at,
				PullURL: "https://github.com/o/r/pull/" + id, PullNumber: 3,
				Files: []nodes.WrittenFile{{Path: ".ai/specs/" + spec + "/spec.md", Before: []byte("a"), After: []byte("b")}}})
		}))
	}
	page := func() (sets map[string]map[string]any) {
		e.Get(strings.TrimSuffix(at, "/documents")).Prop(e, "specSets", &sets)
		return sets
	}
	if got := page(); len(got) != 0 {
		e.Errorf("%v", got)
	}
	set("1", "reel", then, nodes.ChangeMerged)
	set("2", "reel", then.Add(time.Hour), nodes.ChangeOpened)
	set("3", "epic", then, nodes.ChangeMerged)
	got := page()
	if len(got) != 2 || got["reel"]["id"] != "2" || got["reel"]["state"] != "opened" || got["reel"]["url"] != "https://github.com/o/r/pull/2" || got["epic"]["id"] != "3" {
		e.Errorf("%v", got)
	}
}
