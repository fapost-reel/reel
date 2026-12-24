package lead_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

const extraDoc = ".ai/knowledge/conventions/extra.md"

// extra is a commit with the global documents and one more, of this front matter.
func extra(front string) knowledge.Base {
	b := knows("")
	b.Docs[extraDoc] = []byte("---\nid: extra\ntype: convention\nstatus: active\nsummary: s\n" + front + "---\nBODY-extra\n")
	b.Tree[extraDoc] = knowledge.File{Object: strings.Repeat("e", 40), Regular: true}
	return b
}

// touches is the output of a stage that writes a change of one file.
func touches(file string) turn {
	hash := strings.Repeat("0", 40)
	patch := fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n+x\n", file, file, file, file)
	made, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "report\n", Base: hash, Tree: hash, Patch: patch})
	if err != nil {
		panic(err)
	}
	return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Change, Artifact: made}}
}

// AC-02: what the gate asks for is what the stage it sends the change back to is given, so one
// return ends it.
func TestTheReturnedStageIsGivenWhatTheGateAsksFor(t *testing.T) {
	for name, c := range map[string]struct {
		knows knowledge.Base
		// shape changes the T1 route, during runs while the verification does.
		shape  func(route *process.Route)
		during func(w *world)
		writer string
		reason string
	}{
		"a domain added during the verification": {
			knows:  extra("domains: [billing]\npaths: []\nstages: [implement]\n"),
			during: func(w *world) { w.tasks.SetDomains("a", "billing") },
			writer: "implement", reason: "stage: implement; domain: billing"},
		"a verification that does not read the change": {
			knows: extra("domains: []\npaths: [src/secret.go]\n"),
			shape: func(route *process.Route) {
				verify := &route.Stages[2]
				verify.Inputs = slices.DeleteFunc(slices.Clone(verify.Inputs), func(k artifacts.Kind) bool { return k == artifacts.Change })
			},
			writer: "implement", reason: "paths: src/secret.go"},
		"a change stage with another name": {
			knows: knows(""),
			shape: func(route *process.Route) { route.Stages[1].Name = "build" },
			// The fake's commit gains the document after the stages have read it, as one that is bound
			// late does.
			during: func(w *world) {
				w.source.Knows = extra("domains: []\npaths: []\nstages: [implement]\nload: stage\n")
			},
			writer: "build", reason: "load: stage; stage: implement"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.source.Proc = processtest.Gated()
				route := w.source.Proc.Routes[process.T1]
				route.Stages = slices.Clone(route.Stages)
				if c.shape != nil {
					c.shape(&route)
				}
				w.source.Proc.Routes[process.T1] = route
				w.source.Knows = c.knows
				w.agent.do = func(req executors.Request) turn {
					if req.Output == artifacts.Change {
						return touches("src/secret.go")
					}
					if req.Stage == "verify" && c.during != nil {
						c.during(w)
					}
					return turn{}
				}
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				want := []string{"analyze", c.writer, "verify", c.writer, "verify", "consolidate"}
				if w.run(r.ID).Status != nodes.RunCompleted || !slices.Equal(w.agent.stages(), want) {
					t.Fatal(w.state(r.ID), w.events(r.ID, "knowledge.not_given"))
				}
				back := w.agent.requests()[3]
				var told string
				for _, in := range back.Inputs {
					if in.Kind == artifacts.Findings {
						told = string(in.Content)
					}
				}
				if !strings.Contains(string(back.Knowledge), "BODY-extra") || !strings.Contains(told, extraDoc+" ("+c.reason+")") {
					t.Errorf("%s\n%s", told, back.Knowledge)
				}
			})
		})
	}
}
