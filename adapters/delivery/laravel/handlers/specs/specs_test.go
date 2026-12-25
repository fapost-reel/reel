package specs_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
)

const commit = "abababababababababababababababababababab"

// leader stands for the leader.
type leader struct {
	read  lead.Specs
	err   error
	asked int
}

func (l *leader) ReadSpecs(context.Context, string) (lead.Specs, error) {
	l.asked++
	return l.read, l.err
}

func given() lead.Specs {
	return lead.Specs{Commit: commit, Files: []jigformat.SpecFiles{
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

// The answer the tests of the page read is the handler's own, but for the handles.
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
				i["handle"] = "H"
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
