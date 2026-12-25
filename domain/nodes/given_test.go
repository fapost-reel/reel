package nodes_test

import (
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

// What a run was given is what a completed attempt of its chain read: each document once, as it was
// read last, by its real name. What a broken off attempt was offered is not among them.
func TestTheDocumentsARunWasGiven(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	odd := "a \"b\"\nc.md"
	h.handed(output(artifacts.Specification), nodes.Told{Stage: "analyze", Given: []knowledge.Given{
		{Object: "1", Path: "RULES.md", Reason: "global"},
		{Object: "2", Path: odd, Reason: "paths: **"},
	}})
	h.handed(failure("network"), nodes.Told{Stage: "implement", Given: []knowledge.Given{{Object: "3", Path: "lost.md", Reason: "global"}}})
	h.handed(output(artifacts.Change), nodes.Told{Stage: "implement", Given: []knowledge.Given{{Object: "4", Path: "RULES.md", Reason: "global"}}})

	var got []knowledge.Given
	run := h.run(r.ID)
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		got, err = nodes.GivenDocuments(tx, run)
		return err
	}))
	want := []knowledge.Given{{Object: "4", Path: "RULES.md"}, {Object: "2", Path: odd}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}
