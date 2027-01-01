package lead_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// bareFolder stands for the git of a folder being connected.
type bareFolder struct {
	attach.Folder
	held   error
	branch attach.BranchState
	plan   attach.Proposal
	asked  int
}

func (f *bareFolder) Free(context.Context, string) error { return f.held }

func (f *bareFolder) Branch(context.Context, string) (attach.Branch, error) {
	f.asked++
	return attach.Branch{State: f.branch, On: "main"}, nil
}

func (f *bareFolder) Propose(context.Context, string, *attach.Tracker) (attach.Proposal, error) {
	f.asked++
	return f.plan, nil
}

type readings struct {
	*dialogs
	l      *lead.Leader
	folder *bareFolder
	path   string
	turns  int
}

func newReadings(t *testing.T) *readings {
	d, l := newDialogs(t)
	f := &bareFolder{branch: attach.BranchNone, plan: attach.Proposal{Base: base, Total: 214, Overview: []byte("Documents asked for: glossary, rules.\n"),
		Plan: attach.Plan{Bare: true, Blank: []string{attach.Glossary, attach.Rules}}}}
	l.Folder = f
	r := &readings{dialogs: d, l: l, folder: f, path: nodes.RealFolder(t.TempDir())}
	r.must(l.Engine.SetTrust(r.ctx, "", r.path, true))
	return r
}

func (r *readings) start() (executors.Conversation, error) {
	r.turns++
	return r.l.ReadFolder(r.ctx, r.path, "dialog-R"+strings.Repeat("x", r.turns), false)
}

func (r *readings) started() executors.Conversation {
	r.t.Helper()
	c, err := r.start()
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// kept is the reading of the folder, nil when there is none.
func (r *readings) kept() *attach.Reading {
	r.t.Helper()
	got, err := r.engine(r.store).ReadingOf(r.ctx, r.path)
	if errors.Is(err, nodes.ErrNotFound) {
		return nil
	}
	r.must(err)
	var out attach.Reading
	r.must(json.Unmarshal(got.Content, &out))
	return &out
}

// events are those of readings, each with its project and reason.
func (r *readings) events() (out []string) {
	r.dialogs.read(func(tx nodes.Tx) error {
		all, err := tx.Events(0, 0)
		for _, e := range all {
			if strings.HasPrefix(e.Type, "reading.") {
				out = append(out, strings.Join([]string{e.Type, e.Project, e.Reason}, "|"))
			}
		}
		return err
	})
	return out
}

func (r *readings) free() bool {
	release, err := r.l.HoldFolder(r.path)
	if err == nil {
		release()
	}
	return err == nil
}

func proposal(glossary string) []byte {
	out, _ := json.Marshal(map[string]any{"read": 58, "notRead": []string{"legacy"}, "unsure": []string{},
		"glossary": "# Glossary\n\n" + glossary, "rules": "# Rules and Invariants\n\n- One. Source: a\n"})
	return out
}

// settled runs the test with a leader that has swept.
func settled(t *testing.T, test func(r *readings)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		r := newReadings(t)
		defer run(r.world, r.l)()
		settle()
		test(r)
	})
}

func TestAFolderIsReadInACopyWithNoRightsBeyondReading(t *testing.T) {
	settled(t, func(r *readings) {
		c := r.started()
		talk := r.talker.talks[0]
		classify := r.source.Proc.Unclassed.Stages[0].Executor
		if talk.Executor != classify || !talk.ReadOnly || talk.Reel != nil || talk.Tools != nil || talk.Keep || talk.Memory != nil ||
			talk.Patch != nil || talk.Result != "knowledge.json" || string(talk.Instruction) != string(process.Reading()) {
			t.Errorf("told %+v", talk)
		}
		if len(talk.Files) != 1 || talk.Files[0].Name != "1-overview.md" || !strings.HasPrefix(string(talk.Files[0].Content), "Documents asked for") {
			t.Errorf("files %+v", talk.Files)
		}
		if r.trees.repos[0] != r.path || r.trees.from[0] != base {
			t.Errorf("copied %q at %q", r.trees.repos, r.trees.from)
		}
		if err := talk.Check(r.ctx, proposal("Ours.")); err != nil {
			t.Error(err)
		}
		if err := talk.Check(r.ctx, []byte(`{"read":1,"glossary":"# Glossary\n"}`)); err == nil {
			t.Error("a missing document is taken")
		}
		if r.kept() != nil {
			t.Error("kept while the agent is at work")
		}
		r.talker.last.cost, r.talker.last.priced = 0.5, true
		r.talker.last.end(proposal("Ours."))
		// What the page gets is that they are ready, and only once they are kept.
		result, err := c.Result()
		if err != nil || string(result) != `{"ready":true}` {
			t.Fatalf("%q %v", result, err)
		}
		kept := r.kept()
		if kept == nil || kept.Commit != base || kept.Files != 214 || kept.Read != 58 || kept.USD != 0.5 || !kept.Priced || kept.At.IsZero() ||
			len(kept.Documents) != 2 {
			t.Fatalf("%+v", kept)
		}
		if r.free() {
			t.Error("the place is given up while the conversation is open")
		}
		r.must(c.Close(r.ctx))
		r.must(c.Close(r.ctx))
		if !r.free() {
			t.Error("the place stays")
		}
		if got := r.does.all(); !slices.Contains(got, "remove dialog-Rx") {
			t.Errorf("did %q", got)
		}
		want := []string{"reading.started||" + r.path, "reading.ended||" + r.path + ": documents ready"}
		if got := r.events(); !slices.Equal(got, want) {
			t.Errorf("journalled %q", got)
		}
		var noted []nodes.Connection
		r.dialogs.read(func(tx nodes.Tx) (err error) { noted, err = tx.Connections(); return err })
		if len(noted) != 1 || noted[0].Path != r.path {
			t.Errorf("noted %+v", noted)
		}
	})
}

func TestTheDocumentsAreKeptWhenThePageGoesAsTheAgentEnds(t *testing.T) {
	settled(t, func(r *readings) {
		c := r.started()
		r.talker.last.end(proposal("Ours."))
		r.must(c.Close(r.ctx))
		if r.kept() == nil {
			t.Fatal("lost")
		}
		if got := r.events(); !strings.HasSuffix(got[len(got)-1], ": documents ready") {
			t.Errorf("%q", got)
		}
	})
}

func TestADiscussionKeepsTheEarlierDocumentsUntilItEndsInNewOnes(t *testing.T) {
	for name, end := range map[string]func(r *readings, c executors.Conversation){
		"cut off": func(*readings, executors.Conversation) {},
		"empty":   func(r *readings, _ executors.Conversation) { r.talker.last.end(nil) },
		"not taken": func(r *readings, c executors.Conversation) {
			r.talker.last.end([]byte(`{}`))
			if result, err := c.Result(); err == nil || result != nil {
				r.t.Errorf("%q %v", result, err)
			}
		},
		"the agent failed": func(r *readings, _ executors.Conversation) {
			r.talker.last.err = errors.New("gone")
			r.talker.last.end(nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			settled(t, func(r *readings) {
				first := r.started()
				r.talker.last.end(proposal("Earlier."))
				r.must(first.Close(r.ctx))

				c := r.started()
				files := r.talker.talks[1].Files
				if len(files) != 2 || files[1].Name != "2-earlier.json" {
					t.Fatalf("%+v", files)
				}
				var given map[string]any
				r.must(json.Unmarshal(files[1].Content, &given))
				if len(given) != 5 || given["glossary"] != "# Glossary\n\nEarlier.\n" || given["read"] != 58.0 || given["notRead"] == nil {
					t.Errorf("%v", given)
				}
				end(r, c)
				r.must(c.Close(r.ctx))
				if kept := r.kept(); kept == nil || !strings.Contains(kept.Documents[attach.Glossary], "Earlier") {
					t.Errorf("%+v", kept)
				}
				if !r.free() {
					t.Error("the place stays")
				}
			})
		})
	}
}

// unwritable is a store that takes no write once it is told.
type unwritable struct {
	nodes.Store
	broken *bool
}

func (u unwritable) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if *u.broken {
		return errors.New("the disk is full")
	}
	return u.Store.Write(ctx, fn)
}

func TestThePageIsNotToldOfDocumentsThatWereNotKept(t *testing.T) {
	settled(t, func(r *readings) {
		broken := false
		r.l.Engine.Store = unwritable{r.l.Engine.Store, &broken}
		c := r.started()
		broken = true
		r.talker.last.end(proposal("Ours."))
		if result, err := c.Result(); err == nil || result != nil || !strings.Contains(err.Error(), "disk is full") {
			t.Errorf("%q %v", result, err)
		}
		broken = false
		r.must(c.Close(r.ctx))
		if r.kept() != nil || !r.free() {
			t.Error("kept, or the place stays")
		}
	})
}

func TestOneFolderHasOneThingUnderWay(t *testing.T) {
	settled(t, func(r *readings) {
		c := r.started()
		if _, err := r.l.HoldFolder(r.path); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "An agent is reading this folder") {
			t.Errorf("a press: %v", err)
		}
		if _, err := r.start(); err == nil || len(r.talker.talks) != 1 {
			t.Errorf("a second agent: %v", err)
		}
		// A switch of builds waits for it.
		if in, err := r.l.Engine.CloseIfIdle(r.ctx, "a switch"); err != nil || len(in) != 1 || in[0].Kind != nodes.WorkDialog || in[0].What != r.path {
			t.Errorf("in the way: %+v %v", in, err)
		}
		r.l.Engine.Reopen()
		r.must(c.Close(r.ctx))

		release, err := r.l.HoldFolder(r.path)
		r.must(err)
		asked := r.folder.asked
		if _, err := r.start(); err == nil || len(r.talker.talks) != 1 || r.folder.asked != asked {
			t.Errorf("during a press: %v", err)
		}
		release()
		r.must(r.started().Close(r.ctx))
	})
}

func TestNeitherGitNorAnAgentStartsWhereItMayNot(t *testing.T) {
	for name, tt := range map[string]struct {
		set func(r *readings)
		git bool
	}{
		"git held off": {func(r *readings) { r.folder.held = errors.New("held") }, false},
		"the other line's": {func(r *readings) {
			r.l.Engine.MayAdd = func(context.Context, string) error { return nodes.Elsewhere("stable's") }
		}, false},
		"a branch is there":  {func(r *readings) { r.folder.branch = attach.BranchWaits }, true},
		"Jig is there":       {func(r *readings) { r.folder.plan.Bare = false }, true},
		"nothing to propose": {func(r *readings) { r.folder.plan.Blank = nil }, true},
		"Reel drains":        {func(r *readings) { r.l.Engine.Drain("about to switch builds") }, true},
		"no agent starts":    {func(r *readings) { r.talker.talkErr = errors.New("no CLI") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			settled(t, func(r *readings) {
				tt.set(r)
				if c, err := r.start(); c != nil || err == nil {
					t.Fatalf("started: %v", err)
				}
				if (r.folder.asked > 0) != tt.git {
					t.Errorf("git asked %d times", r.folder.asked)
				}
				if name != "no agent starts" && (len(r.talker.talks) != 0 || len(r.trees.made()) != 0) {
					t.Errorf("talks %v, trees %v", r.talker.talks, r.trees.made())
				}
				if !r.free() || len(r.events()) != 0 {
					t.Errorf("the place stays, or %q", r.events())
				}
			})
		})
	}
}

func TestAProjectsFolderIsReadUnderItsProject(t *testing.T) {
	settled(t, func(r *readings) {
		p, err := r.l.Engine.AddProject(r.ctx, r.path)
		r.must(err)
		c := r.started()
		r.talker.last.end(proposal("Ours."))
		r.must(c.Close(r.ctx))
		var noted []nodes.Connection
		r.dialogs.read(func(tx nodes.Tx) (err error) { noted, err = tx.Connections(); return err })
		if r.kept() == nil || len(noted) != 0 {
			t.Errorf("%+v %+v", r.kept(), noted)
		}
		if got := r.events(); len(got) != 2 || !strings.HasPrefix(got[1], "reading.ended|"+p.ID+"|") {
			t.Errorf("%q", got)
		}
	})
}
