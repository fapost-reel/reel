package nodes_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	goPassed    = "go: tests (go test): pass (go version go9)\n"
	dartUnknown = "dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n"
)

// reported is a verification with the lines in Reel's section, asked for by Reel or not.
func reported(asked bool, lines string) executors.Result {
	return executors.Result{Status: executors.Completed, Kind: artifacts.Verification, Checked: asked,
		Artifact: []byte("---\nresult: passed\nchecks: passed\njudged: 1\n---\n\n## Checks run by Reel\n\n" + lines +
			"\n## The agent's report\n\n## Judged\n\n" + proofRow + "\n")}
}

func (h *harness) own(run string) (own nodes.OwnChecks) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { own, err = nodes.OwnChecksOf(tx, run); return err }))
	return own
}

// verified takes a new run through its verification.
func verified(t *testing.T, res executors.Result) (*harness, nodes.Run) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, output(artifacts.Change))
	h.end(r.ID, res)
	return h, r
}

// What Reel did not ask for it did not run, whatever the document says, and the sent work says what
// was not run.
func TestAVerificationSaysWhatReelRan(t *testing.T) {
	for name, c := range map[string]struct {
		res  executors.Result
		want nodes.OwnChecks
		note string
	}{
		"all":               {reported(true, goPassed), nodes.OwnChecks{Known: true, Ran: true}, ""},
		"not asked for":     {reported(false, goPassed), nodes.OwnChecks{Known: true}, "The project's checks: Reel ran none of its own."},
		"asked and nothing": {reported(true, dartUnknown), nodes.OwnChecks{Known: true}, "The project's checks: Reel ran none of its own."},
		"a part": {reported(true, goPassed+dartUnknown), nodes.OwnChecks{Known: true, Ran: true, Without: []string{"dart"}},
			"The project's checks: Reel does not run those of dart."},
	} {
		h, r := verified(t, c.res)
		if got := h.own(r.ID); !reflect.DeepEqual(got, c.want) || got.All() != (c.note == "") {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		notes, err := h.engine.Notes(h.ctx, r.ID)
		h.must(err)
		said := slices.DeleteFunc(notes, func(n string) bool { return !strings.HasPrefix(n, "The project's checks: ") })
		if c.note == "" && len(said) != 0 || c.note != "" && !slices.Equal(said, []string{c.note}) {
			t.Errorf("%s: the pull request says %q, want %q", name, said, c.note)
		}
	}
}

// A run without the record, or with a word another Reel wrote, is not known: never checked, and no error
// that would stop the merges of others. The pull request says nothing of it.
func TestNotKnownIsNotChecked(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	for _, word := range []string{"", "all of it", "part", "everything", " "} {
		if word != "" {
			h.wrote(r, "checks.ran", "all")
			h.wrote(r, "checks.ran", word)
		}
		if got := h.own(r.ID); got.Known || got.All() || got.Lack() == "" {
			t.Errorf("%q: %+v", word, got)
		}
		notes, err := h.engine.Notes(h.ctx, r.ID)
		if err != nil || len(notes) != 0 {
			t.Errorf("%q: %q, %v", word, notes, err)
		}
	}
}

// The last verification decides: a green one before it says nothing of the work that was changed since.
func TestTheLastVerificationSaysWhatRan(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.classed(nodes.Free, process.T1, "")
	run := h.last().ID
	turns := 0
	for range 20 {
		r := h.run(run)
		if r.Status != nodes.RunRunning {
			break
		}
		stage, _ := r.Route.Stage(h.node(run).Stage)
		if stage.Output != artifacts.Verification {
			h.end(run, output(stage.Output))
			continue
		}
		if turns++; turns == 1 {
			first := reported(true, goPassed+"go: vet: fail (x)\n")
			first.Artifact = []byte(strings.Replace(string(first.Artifact), "result: passed\nchecks: passed", "result: failed\nchecks: failed", 1))
			first.Framed = true
			h.end(run, first)
			if !h.own(run).All() {
				t.Fatalf("control: %+v", h.own(run))
			}
			continue
		}
		h.end(run, reported(true, dartUnknown))
	}
	if got := h.own(run); turns != 2 || !got.Known || got.Ran {
		t.Errorf("%d turns, %+v", turns, got)
	}
}

// The message about a merge does not call work checked that Reel did not check.
func TestTheQuestionAboutUncheckedWork(t *testing.T) {
	for word, want := range map[string]string{
		"all":       "The checks passed. Merge?",
		"none":      "The checks of the pull request passed, but Reel ran none of its own. Merge?",
		"part dart": "The checks of the pull request passed, but Reel does not run those of dart. Merge?",
		"":          "The checks of the pull request passed, but Reel cannot tell whether it ran its own. Merge?",
	} {
		h, r := sentRun(t, func(h *harness, r nodes.Run) {
			if word != "" {
				h.wrote(r, "checks.ran", word)
			}
		})
		h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
		if got := h.heard(nodes.ChannelMac); len(got) != 1 || lastLine(got[0]) != want {
			t.Errorf("%q: %q, want %q", word, got, want)
		}
	}
}
