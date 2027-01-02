package lead_test

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	docs  = ".ai/knowledge/"
	moved = "cccccccccccccccccccccccccccccccccccccccc"
	// approved is the hash a document records of the file it links, as it was then.
	approved = "1111111111111111111111111111111111111111"
)

func document(id, kind, status string, more ...string) string {
	return "---\n" + strings.Join(append([]string{"id: " + id, "type: " + kind, "status: " + status, "summary: S.", "domains: [core]"}, more...), "\n") + "\n---\nbody\n"
}

func hashOf(content string) string {
	sum := sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content))
	return hex.EncodeToString(sum[:])
}

// knowing gives the knowledge of each commit of the publisher, and the branches kept there.
type knowing struct {
	*processtest.Source
	pub *publisher
}

func (k knowing) Knowledge(_ context.Context, _, commit string) (knowledge.Base, error) {
	k.pub.mu.Lock()
	defer k.pub.mu.Unlock()
	b := knowledge.Base{Docs: map[string][]byte{}, Sources: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for path, content := range k.pub.docs[commit] {
		b.Tree[path] = knowledge.File{Object: hashOf(content), Regular: true}
		if strings.HasPrefix(path, docs) {
			b.Docs[path] = []byte(content)
		} else {
			b.Sources[path] = []byte(content)
		}
	}
	return b, nil
}

func (k knowing) BranchTaken(_ context.Context, _, name string) (bool, error) {
	k.pub.mu.Lock()
	defer k.pub.mu.Unlock()
	_, ok := k.pub.kept[name]
	return ok, nil
}

type forgeBranches struct{ pub *publisher }

func (f forgeBranches) BranchTipsOnForge(_ context.Context, _, _, name string) ([]nodes.Tip, error) {
	f.pub.mu.Lock()
	defer f.pub.mu.Unlock()
	return tipsOf(f.pub.pushed, name), f.pub.fails["branches"]
}

func tipsOf(branches map[string]string, name string) (out []nodes.Tip) {
	for branch, commit := range branches {
		if branch == name || strings.HasPrefix(branch, name+"/") {
			out = append(out, nodes.Tip{Name: branch, Commit: commit})
		}
	}
	return out
}

func (f forgeBranches) BranchOnForge(_ context.Context, _, _, name string) (bool, error) {
	f.pub.mu.Lock()
	defer f.pub.mu.Unlock()
	_, ok := f.pub.pushed[name]
	return ok, f.pub.fails["branches"]
}

// deciding is a world whose default branch holds two proposals and two linked documents.
type deciding struct{ *publishing }

func newDeciding(t *testing.T) *deciding {
	t.Helper()
	w := &deciding{newPublishing(t)}
	w.pub.docs[base] = map[string]string{
		docs + "GLOSSARY.md": "# G\n", docs + "ARCHITECTURE.md": "# A\n", docs + "RULES.md": "# R\n",
		docs + "a.md": document("a", "feature", "proposed"), docs + "b.md": document("b", "feature", "proposed"),
		docs + "s.md":   document("s", "convention", "proposed", "source: docs/x.md"),
		docs + "old.md": document("old", "convention", "active", "source: docs/y.md", "source_hash: "+approved),
		"docs/x.md":     "x\n", "docs/y.md": "y\n",
	}
	w.pub.blobs[approved] = "y as it was\n"
	w.bases = &bases{commit: base}
	return w
}

func (w *deciding) leader() *lead.Leader {
	l := w.publisherLeader()
	l.Engine.Source = knowing{w.source, w.pub}
	l.Engine.Forge = forgeBranches{w.pub}
	return l
}

func (w *deciding) daemon() (stop func()) { return run(w.world, w.leader()) }

// main moves the default branch: the files given are written over it, and "" removes one.
func (w *deciding) main(changes map[string]string) {
	w.pub.mu.Lock()
	all := maps.Clone(w.pub.docs[base])
	team := w.pub.files[base]
	for path, content := range changes {
		switch {
		case path == ".ai/config.yaml":
			team = content
		case content == "":
			delete(all, path)
		default:
			all[path] = content
		}
	}
	w.pub.docs[moved], w.pub.files[moved] = all, team
	w.pub.mu.Unlock()
	w.bases.mu.Lock()
	w.bases.commit = moved
	w.bases.mu.Unlock()
}

// shown is what a person marks on the page: a verdict on each document as it was read.
func (w *deciding) shown(marks ...string) (out []knowledge.Decision) {
	w.t.Helper()
	read, err := w.leader().ReadKnowledge(w.ctx, w.project)
	w.must(err)
	for _, mark := range marks {
		verdict, id, _ := strings.Cut(mark, " ")
		out = append(out, knowledge.Decision{Verdict: knowledge.Verdict(verdict), ID: id, Path: docs + id + ".md", Shown: knowledge.Shown(read.Base, docs+id+".md")})
	}
	return out
}

func (w *deciding) decide(marks ...string) (nodes.FileChange, error) {
	w.t.Helper()
	return w.leader().SendDecisions(w.ctx, w.project, w.shown(marks...))
}

func (w *deciding) sets() (out []nodes.FileChange) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(w.project, nodes.KnowledgeDecisions)
		return err
	})
	return out
}

func heldIDs(err error) string {
	var h *nodes.HeldError
	if errors.As(err, &h) {
		return strings.Join(h.IDs, " ")
	}
	return ""
}

// What is accepted is what the person was shown: another text of a document or of the file it links
// sends nothing, and the documents that moved are named.
func TestOnlyWhatWasShownIsDecided(t *testing.T) {
	for name, c := range map[string]struct {
		changes map[string]string
		moved   []string
	}{
		"the text":        {map[string]string{docs + "a.md": document("a", "feature", "proposed") + "more\n"}, []string{"a"}},
		"the linked file": {map[string]string{"docs/x.md": "other\n"}, []string{"s"}},
		"a removed one":   {map[string]string{docs + "a.md": ""}, []string{"a"}},
	} {
		w := newDeciding(t)
		decisions := w.shown("accept a", "accept s")
		w.main(c.changes)
		_, err := w.leader().SendDecisions(w.ctx, w.project, decisions)
		var said *lead.MovedError
		if !errors.As(err, &said) || !errors.Is(err, nodes.ErrFileChanged) || !slices.Equal(said.IDs, c.moved) {
			t.Errorf("%s: %v", name, err)
		}
		if len(w.sets()) != 0 || len(w.pub.built) != 0 {
			t.Errorf("%s: recorded %d, built %d", name, len(w.sets()), len(w.pub.built))
		}
	}
	// Elsewhere the default branch may move.
	w := newDeciding(t)
	decisions := w.shown("accept a")
	w.main(map[string]string{"docs/x.md": "other\n", "code.go": "package c\n"})
	sent, err := w.leader().SendDecisions(w.ctx, w.project, decisions)
	w.must(err)
	if sent.Base != moved || len(sent.Files) != 1 || !strings.Contains(string(sent.Files[0].After), "status: active") {
		t.Errorf("%+v", sent)
	}
}

// Right before the merge the default branch is read anew: what moved on it, and what it would break
// or forbid by now, leaves the pull request open. So does a change of the team's file.
func TestWhatMovedIsNotMerged(t *testing.T) {
	for name, c := range map[string]struct {
		settings bool
		changes  map[string]string
		says     string
	}{
		"a text below":         {false, map[string]string{docs + "a.md": document("a", "feature", "proposed") + "more\n"}, "changed on the default branch since you saw it, so it was not merged: a"},
		"a linked file":        {false, map[string]string{"docs/x.md": "other\n"}, "since you saw it, so it was not merged: s"},
		"knowledge it breaks":  {false, map[string]string{docs + "n.md": document("n", "feature", "active", "requires: [old]")}, "would break the knowledge"},
		"a rule of the team":   {false, map[string]string{".ai/config.yaml": teamFile + "forge: none\n"}, "forge: none"},
		"a script of the team": {false, map[string]string{".ai/config.yaml": teamFile + "hooks.ship: [a.sh]\n"}, "hooks.ship"},
		"the team's file":      {true, map[string]string{".ai/config.yaml": teamFile + "forge: auto\n"}, ".ai/config.yaml has changed on the default branch since you saw it"},
		"the team's file gone": {true, map[string]string{".ai/config.yaml": ""}, "has changed on the default branch"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				var sent nodes.FileChange
				var err error
				if c.settings {
					sent, err = w.send()
				} else {
					sent, err = w.decide("accept a", "reject b", "accept s", "reject old")
				}
				w.must(err)
				w.main(c.changes)
				if name == "the team's file gone" {
					w.pub.mu.Lock()
					delete(w.pub.files, moved)
					w.pub.mu.Unlock()
				}
				stop := w.daemon()
				defer stop()
				settle()
				got := w.change(sent.ID)
				if got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, c.says) || len(w.merges()) != 0 {
					t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
				}
			})
		})
	}
}

// Where no check runs a set is merged all the same, since the person saw all of it; a red one holds it.
func TestASetIsMergedWithoutChecks(t *testing.T) {
	for name, c := range map[string]struct {
		state  forge.State
		want   nodes.ChangeState
		merged int
	}{
		"no check": {forge.State{}, nodes.ChangeMerged, 1},
		"green":    {forge.State{Passed: 1}, nodes.ChangeMerged, 1},
		"red":      {forge.State{Passed: 1, Failed: 1}, nodes.ChangeOpened, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				w.outbox.state = c.state
				stop := w.daemon()
				defer stop()
				sent, err := w.decide("accept a")
				w.must(err)
				settle()
				if got := w.change(sent.ID); got.State != c.want || len(w.merges()) != c.merged {
					t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
				}
			})
		})
	}
}

// A set goes as far as the project's level and no further.
func TestDecisionsKeepToTheLevel(t *testing.T) {
	for _, c := range []struct {
		name   string
		level  reach.Level
		origin bool
		steps  []string
		state  nodes.ChangeState
		merged int
	}{
		{"commit", reach.Commit, true, []string{"keep"}, nodes.ChangeKept, 0},
		{"branch", reach.Branch, true, []string{"push"}, nodes.ChangePushed, 0},
		{"shown first", reach.Ask, true, []string{"push", "open"}, nodes.ChangeOpened, 0},
		{"pull request", reach.PullRequest, true, []string{"push", "open"}, nodes.ChangeOpened, 0},
		{"merge", reach.Merge, true, []string{"push", "open"}, nodes.ChangeMerged, 1},
		{"no origin", reach.Merge, false, []string{"keep"}, nodes.ChangeKept, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				w.pub.origin = c.origin
				w.reach(c.level)
				stop := w.daemon()
				defer stop()
				sent, err := w.decide("accept a", "reject b")
				w.must(err)
				settle()
				got := w.change(sent.ID)
				if !slices.Equal(w.pub.steps(), c.steps) || got.State != c.state || len(w.merges()) != c.merged {
					t.Errorf("did %q, %s %q, merged %q", w.pub.steps(), got.State, got.Reason, w.merges())
				}
				if !strings.HasPrefix(sent.Branch, "task/knowledge-") || len(sent.Branch) != len("task/knowledge-")+8 {
					t.Errorf("branch %q", sent.Branch)
				}
			})
		})
	}
}

// The team's rules hold a set as they hold a change of the team's file.
func TestATeamRuleStopsASet(t *testing.T) {
	for _, c := range []struct {
		file, says string
		always     bool
	}{
		{"git.flow: staging\n", "git.flow", true},
		{"hooks.ship: [a.sh]\n", "hooks.ship", false},
		{"hooks.ready: [a.sh]\n", "hooks.ready", false},
		{"forge: none\n", "forge: none", false},
		{"git.base_branch: develop\n", "develop", false},
		{"git:\n  flow: direct\n", "format", true},
	} {
		for _, level := range []reach.Level{reach.Ask, reach.PullRequest, reach.Merge, reach.Commit, reach.Branch} {
			w := newDeciding(t)
			w.pub.files[base] = c.file
			w.reach(level)
			_, err := w.decide("accept a")
			allowed := !c.always && (level == reach.Commit || level == reach.Branch)
			if allowed && err != nil || !allowed && (!errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("%s at %s: %v", c.says, level, err)
			}
		}
	}
}

// A level lowered on the way holds from the next step on.
func TestALevelLoweredUnderASet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		sent, err := w.decide("accept a")
		w.must(err)
		w.reach(reach.Commit)
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeFailed || len(w.pub.steps()) != 0 {
			t.Errorf("%s %q, did %q", got.State, got.Reason, w.pub.steps())
		}
	})
}

// A set that would break what is in force is not sent at all.
func TestASetThatBreaksTheKnowledgeIsNotSent(t *testing.T) {
	w := newDeciding(t)
	w.pub.docs[base][docs+"n.md"] = document("n", "feature", "active", "requires: [old]")
	_, err := w.decide("reject old")
	if !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), "n.md") || len(w.sets()) != 0 {
		t.Errorf("%v", err)
	}
}

// A main branch that does not answer is not merged past, and the wait still ends.
func TestASilentMainMergesNothing(t *testing.T) {
	for name, back := range map[string]bool{"for good": false, "for a while": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				sent, err := w.decide("accept a")
				w.must(err)
				w.bases.err = fault{executors.Network}
				stop := w.daemon()
				defer stop()
				settle()
				if got := w.change(sent.ID); got.State != nodes.ChangeWaiting || len(w.merges()) != 0 {
					t.Fatalf("%s: %q", got.State, got.Reason)
				}
				if back {
					w.bases.mu.Lock()
					w.bases.err = nil
					w.bases.mu.Unlock()
					settle()
					if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
						t.Errorf("%s: %q", got.State, got.Reason)
					}
					return
				}
				time.Sleep(time.Hour)
				synctest.Wait()
				if got := w.change(sent.ID); got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, "within 30 minutes") || len(w.merges()) != 0 {
					t.Errorf("%s: %q", got.State, got.Reason)
				}
			})
		})
	}
}

// A set somebody else merged is found merged, not changed: the default branch holds just its bytes.
func TestASetSomebodyMergedIsSaidMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		sent, err := w.decide("accept a")
		w.must(err)
		w.main(map[string]string{docs + "a.md": string(sent.Files[0].After)})
		stop := w.daemon()
		defer stop()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if got := w.change(sent.ID); got.State != nodes.ChangeWaiting || len(w.merges()) != 0 {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		w.outbox.set(func(o *outbox) { o.state = forge.State{Merged: true} })
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged || got.Landed != moved {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

// A forge that does not answer leaves the page the main branch as it was last seen, said to be so,
// and nothing is sent from it.
func TestASilentForgeShowsTheMainLastSeen(t *testing.T) {
	w := newDeciding(t)
	decisions := w.shown("accept a")
	w.bases.err = fault{executors.Network}
	read, err := w.leader().ReadKnowledge(w.ctx, w.project)
	w.must(err)
	if !read.Stale || read.Why == "" || read.Commit != base || len(knowledge.Proposed(read.Base)) != 3 {
		t.Errorf("%t %q %s", read.Stale, read.Why, read.Commit)
	}
	if _, err := w.leader().SendDecisions(w.ctx, w.project, decisions); err == nil || len(w.sets()) != 0 {
		t.Errorf("sent: %v", err)
	}
}

// A forge that hangs is waited for a minute, within the page's own request: it gets the main branch as
// last seen, not an end to the request.
func TestAHangingForgeIsWaitedForAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		w.bases.slow = root
		ctx, cancel := context.WithTimeout(w.ctx, 10*time.Minute)
		defer cancel()
		from := time.Now()
		read, err := w.leader().ReadKnowledge(ctx, w.project)
		w.must(err)
		if took := time.Since(from); took != time.Minute || ctx.Err() != nil {
			t.Errorf("took %s, %v", took, ctx.Err())
		}
		if !read.Stale || read.Why != "the default branch was not fetched within a minute" || read.Commit != base || len(knowledge.Proposed(read.Base)) != 3 {
			t.Errorf("%t %q %s", read.Stale, read.Why, read.Commit)
		}
	})
}

// A daemon that stops after any step goes on with the same branch and commit, and opens no second
// pull request.
func TestASetGoesOnAfterARestart(t *testing.T) {
	for _, at := range []string{"keep", "push", "open", "merge"} {
		t.Run(at, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				if at == "keep" {
					w.reach(reach.Commit)
				}
				sent, err := w.decide("accept a", "accept s")
				w.must(err)
				dying := &mortal{Store: w.store}
				l := w.leader()
				l.Engine = w.engine(dying)
				l.Engine.Source = knowing{w.source, w.pub}
				w.pub.after = func(step string) {
					if step == at {
						dying.kill()
					}
				}
				w.outbox.merging = func() {
					if at == "merge" {
						dying.kill()
					}
				}
				stop := run(w.world, l)
				settle()
				stop()
				if got := w.change(sent.ID); !got.State.UnderWay() {
					t.Fatalf("%s already", got.State)
				}
				w.pub.after, w.outbox.merging = nil, nil
				stop = w.daemon()
				defer stop()
				settle()
				got := w.change(sent.ID)
				want := nodes.ChangeMerged
				if at == "keep" {
					want = nodes.ChangeKept
				}
				if got.State != want || got.Commit != sent.Commit || len(w.pub.pulls) > 1 {
					t.Errorf("%s: %q", got.State, got.Reason)
				}
				steps := w.pub.steps()
				if slices.Sort(steps); len(slices.Compact(slices.Clone(steps))) != len(steps) {
					t.Errorf("a step was taken twice: %q", steps)
				}
			})
		})
	}
}

// A set that ended half way may have left a branch or a pull request, so it holds its documents
// still: a second press opens no second one.
func TestAFailedSetHoldsItsDocuments(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		w.pub.fails["open"] = fault{executors.Authentication}
		stop := w.daemon()
		defer stop()
		sent, err := w.decide("accept a")
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeFailed {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		_, err = w.decide("accept a", "accept b")
		if heldIDs(err) != "a" || len(w.sets()) != 1 {
			t.Errorf("%v, %d sets", err, len(w.sets()))
		}
		again := w.shown("accept a", "accept b")
		again[0].Again = sent.ID
		if _, err := w.leader().SendDecisions(w.ctx, w.project, again); err != nil {
			t.Errorf("anew: %v", err)
		}
	})
}

// A closed pull request and a branch that is gone free the documents; a forge that does not answer
// frees none.
func TestWhatFreesADocument(t *testing.T) {
	for name, c := range map[string]struct {
		level reach.Level
		then  func(p *publisher, branch string)
		free  bool
	}{
		"an open pull request": {reach.PullRequest, func(*publisher, string) {}, false},
		"a closed one":         {reach.PullRequest, func(p *publisher, b string) { p.ended[b] = false }, true},
		"a merged one":         {reach.PullRequest, func(p *publisher, b string) { p.ended[b] = true; delete(p.pushed, b) }, false},
		"a gone branch":        {reach.PullRequest, func(p *publisher, b string) { delete(p.pushed, b) }, true},
		"a gone pushed branch": {reach.Branch, func(p *publisher, b string) { delete(p.pushed, b) }, true},
		"a kept branch":        {reach.Commit, func(*publisher, string) {}, false},
		"a gone kept branch":   {reach.Commit, func(p *publisher, b string) { delete(p.kept, b) }, true},
		"a silent forge": {reach.PullRequest, func(p *publisher, b string) {
			p.ended[b], p.fails["ended"] = false, fault{executors.Network}
		}, false},
		"branches that cannot be asked": {reach.PullRequest, func(p *publisher, b string) {
			delete(p.pushed, b)
			p.fails["branches"] = fault{executors.Network}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDeciding(t)
				w.reach(c.level)
				stop := w.daemon()
				defer stop()
				sent, err := w.decide("accept a")
				w.must(err)
				settle()
				w.pub.mu.Lock()
				c.then(w.pub, sent.Branch)
				w.pub.mu.Unlock()
				read, err := w.leader().ReadKnowledge(w.ctx, w.project)
				w.must(err)
				if waits := len(read.Waiting) == 1; waits == c.free {
					t.Errorf("the page shows %d waiting", len(read.Waiting))
				}
				_, err = w.decide("accept a")
				if c.free && err != nil || !c.free && heldIDs(err) != "a" {
					t.Errorf("%v", err)
				}
			})
		})
	}
}

// A set and a change of the team's file do not hold each other.
func TestASetAndASettingsChangeDoNotHoldEachOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		settings, err := w.send()
		w.must(err)
		set, err := w.decide("accept a")
		w.must(err)
		stop := w.daemon()
		defer stop()
		settle()
		for _, id := range []string{settings.ID, set.ID} {
			if got := w.change(id); got.State != nodes.ChangeMerged {
				t.Errorf("%s: %s %q", got.Kind, got.State, got.Reason)
			}
		}
	})
}

// The page of the settings reads the team's file from the merge of a change of it, never of a set.
func TestTeamCommitPassesOverASet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		sent, err := w.decide("accept a")
		w.must(err)
		w.main(nil)
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged || got.Landed != moved {
			t.Fatalf("%s: %q, landed %q", got.State, got.Reason, got.Landed)
		}
		if got := w.leader().TeamCommit(w.ctx, w.project, base); got != base {
			t.Errorf("read from %s", got)
		}
	})
}

// The commit is named as Jig names it, a title names only ids that call nobody, and the pull request
// lists every document.
func TestASetSaysWhatItDecides(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDeciding(t)
		w.reach(reach.PullRequest)
		stop := w.daemon()
		defer stop()
		_, err := w.decide("accept a", "reject b", "reviewed old")
		w.must(err)
		settle()
		built := w.pub.built[0]
		if want := "Decide knowledge: 3 decisions\n\naccept: a\nreject: b\nreviewed: old\n"; built.Message != want {
			t.Errorf("%q", built.Message)
		}
		pull := w.pub.opened[0]
		if pull.Title != "Decide knowledge: 3 decisions" || !strings.Contains(pull.Body, "- reviewed: `old` in `"+docs+"old.md`\n") {
			t.Errorf("%q\n%s", pull.Title, pull.Body)
		}
	})
	long := "a-document-with-a-very-long-name-that-says-everything-about-itself-twice"
	for id, want := range map[string]struct{ verdict, message, title string }{
		"a":       {"accept", "Accept knowledge: a\n", "Accept knowledge: a"},
		long:      {"accept", "Accept knowledge: " + long + "\n", "Accept knowledge: 1 document"},
		"x-@team": {"reject", "Reject knowledge: 1 document\n", "Reject knowledge: 1 document"},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newDeciding(t)
			w.reach(reach.PullRequest)
			w.pub.docs[base][docs+id+".md"] = document(id, "feature", "proposed")
			stop := w.daemon()
			defer stop()
			_, err := w.decide(want.verdict + " " + id)
			w.must(err)
			settle()
			if got := w.pub.built[0].Message; got != want.message || w.pub.opened[0].Title != want.title {
				t.Errorf("%q, %q", got, w.pub.opened[0].Title)
			}
		})
	}
}

// The file as it was approved is given by the hash the document records, or said to be gone.
func TestTheApprovedSource(t *testing.T) {
	w := newDeciding(t)
	l := w.leader()
	got, had, err := l.ApprovedSource(w.ctx, w.project, base, docs+"old.md")
	if err != nil || !had || string(got) != "y as it was\n" {
		t.Errorf("%q %t %v", got, had, err)
	}
	clear(w.pub.blobs)
	for _, path := range []string{docs + "old.md", docs + "a.md", docs + "none.md"} {
		if got, had, err := l.ApprovedSource(w.ctx, w.project, base, path); err != nil || had || len(got) != 0 {
			t.Errorf("%s: %q %t %v", path, got, had, err)
		}
	}
}
