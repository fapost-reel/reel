package lead_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// sockets stands for the daemon's sockets of conversations.
type sockets struct {
	does *steps
	err  error
}

func (s *sockets) Open(p nodes.Project, conversation string) (string, func() error, error) {
	if s.err != nil {
		return "", nil, s.err
	}
	s.does.add("open " + conversation)
	return "/reel/c/" + conversation + ".sock", func() error {
		s.does.add("shut " + conversation)
		return nil
	}, nil
}

func (s *sockets) Sweep() error {
	s.does.add("sweep sockets")
	return nil
}

func newConversations(t *testing.T) (*dialogs, *lead.Leader, *sockets) {
	d, l := newDialogs(t)
	l.Data = t.TempDir()
	s := &sockets{does: d.does}
	l.Sockets, l.Program = s, "/reel/bin/reel"
	return d, l, s
}

func (d *dialogs) converse(l *lead.Leader, previous string) (executors.Conversation, string) {
	d.t.Helper()
	d.talked++
	name := fmt.Sprintf("dialog-C%d", d.talked)
	c, err := l.Converse(d.ctx, d.project, name, previous, false)
	if err != nil {
		d.t.Fatal(err)
	}
	return c, name
}

// told are the events of the project's conversations.
func (d *dialogs) told() (out []string) {
	d.t.Helper()
	d.read(func(tx nodes.Tx) error {
		events, err := tx.ProjectEvents(d.project, []string{"conversation."})
		for _, e := range events {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", e.Attempt, e.Type, e.Actor, e.Reason)))
		}
		return err
	})
	return out
}

func (d *dialogs) kept(l *lead.Leader, name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(l.Data, "talks", d.project, "conversation", name))
	return string(b), err == nil
}

// A conversation about the project works in a copy, with Reel's tools and no tool that writes, and
// its end leaves neither socket nor copy, and its cost outside every run.
func TestAConversationAboutTheProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		defer run(d.world, l)()
		settle()
		c, name := d.converse(l, "")
		talk := d.talker.talks[0]
		if !talk.ReadOnly || talk.Reel == nil || talk.Reel.Socket != "/reel/c/"+name+".sock" || talk.Reel.Program != "/reel/bin/reel" {
			t.Errorf("tools: %v %+v", talk.ReadOnly, talk.Reel)
		}
		if talk.Result != "" || string(talk.Instruction) != string(process.Conversation()) || len(talk.Files) != 0 || !talk.Keep {
			t.Errorf("talk: %+v", talk)
		}
		// Never the person's checkout: the files there stay as they are whatever the agent writes.
		var p nodes.Project
		d.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(d.project); return err })
		if talk.Tree == "" || talk.Tree == p.Path {
			t.Errorf("the agent works in %q", talk.Tree)
		}
		if !l.Open(name) {
			t.Error("the conversation is not told to be open")
		}
		d.talker.last.cost, d.talker.last.priced = 0.42, true
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		if l.Open(name) {
			t.Error("still told to be open")
		}
		if got, want := d.told(), []string{name + " conversation.started person", name + " conversation.ended reel closed"}; !slices.Equal(got, want) {
			t.Errorf("journal %q", got)
		}
		// The socket goes first: an agent that is not stopped yet has no tools any more.
		steps := d.does.all()
		at := func(step string) int { return slices.Index(steps, step) }
		if at("shut "+name) < 0 || at("shut "+name) > at("stop") || at("remove "+name) < at("stop") {
			t.Errorf("order: %q", steps)
		}
		var spent []journal.Observation
		d.read(func(tx nodes.Tx) (err error) { spent, err = tx.ProjectObservations(d.project); return err })
		if len(spent) != 1 || spent[0].Attempt != name || spent[0].Run != "" || spent[0].Metric != "cost" || spent[0].Value == nil || *spent[0].Value != 0.42 || spent[0].Availability != journal.Estimated {
			t.Errorf("observations %+v", spent)
		}
	})
}

// An agent is told the languages the person chose, after its instruction, and nothing where none is.
func TestTheChosenLanguagesReachTheAgents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		defer run(d.world, l)()
		settle()
		e := d.engine(d.store)
		d.must(e.SetSpokenLanguage(d.ctx, "ru"))
		d.must(e.SetDocumentsLanguage(d.ctx, "de"))
		if err := e.SetSpokenLanguage(d.ctx, "xx"); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("an unknown one: %v", err)
		}
		c, _ := d.converse(l, "")
		told, isAfter := strings.CutPrefix(string(d.talker.talks[0].Instruction), string(process.Conversation()))
		if !isAfter || !strings.Contains(told, "Speak Russian from your first message on.") || !strings.Contains(told, "Documents of the project you write in German, unless") {
			t.Errorf("a conversation is told %q", told)
		}
		d.must(c.Close(d.ctx))

		d.manual("a")
		settle()
		stages := 0
		for _, req := range d.agent.requests() {
			if req.Executor.Runtime == executors.Reel {
				continue
			}
			stages++
			if told := string(req.Language); !strings.Contains(told, "the questions, you write in Russian") || !strings.Contains(told, "in German when the project's knowledge names no language") {
				t.Errorf("%s is told %q", req.Stage, told)
			}
		}
		if stages == 0 {
			t.Error("no stage was started")
		}
	})
}

// A past conversation is gone on with from what was said, which moves to the new one; where the
// project keeps none nothing is on the disk and the end says so.
func TestAPastConversationIsGoneOnWith(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		defer run(d.world, l)()
		settle()
		d.talker.memory = []byte("first")
		c, first := d.converse(l, "")
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		if said, ok := d.kept(l, first); !ok || !strings.HasSuffix(said, "first") {
			t.Fatalf("kept %v %q", ok, said)
		}
		d.talker.memory = []byte("second")
		c, second := d.converse(l, first)
		if got := string(d.talker.talks[1].Memory); got != "first" {
			t.Errorf("it goes on from %q", got)
		}
		if _, ok := d.kept(l, first); ok {
			t.Error("the memory stayed with the earlier one")
		}
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		if said, ok := d.kept(l, second); !ok || !strings.HasSuffix(said, "second") {
			t.Errorf("kept %v %q", ok, said)
		}
		if got := d.told(); got[2] != second+" conversation.started person "+first {
			t.Errorf("journal %q", got)
		}
		// It stays 30 days.
		time.Sleep(29 * 24 * time.Hour)
		synctest.Wait()
		if _, ok := d.kept(l, second); !ok {
			t.Error("gone within 30 days")
		}
		time.Sleep(2 * 24 * time.Hour)
		c, _ = d.converse(l, "")
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		if _, ok := d.kept(l, second); ok {
			t.Error("kept beyond 30 days")
		}

		// The setting is changed to keep nothing: what was kept goes, and a new end says why.
		d.talker.memory = []byte("third")
		c, third := d.converse(l, "")
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		if err := l.Engine.SetConversations(d.ctx, d.project, nodes.NewConversation); err != nil {
			t.Fatal(err)
		}
		c, fourth := d.converse(l, "")
		talk := d.talker.talks[len(d.talker.talks)-1]
		if talk.Keep || talk.Memory != nil {
			t.Errorf("talk keeps %v %q", talk.Keep, talk.Memory)
		}
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{third, fourth} {
			if _, ok := d.kept(l, name); ok {
				t.Errorf("%s is on the disk", name)
			}
		}
		if got := d.told(); got[len(got)-1] != fourth+" conversation.ended reel closed; not kept: setting" {
			t.Errorf("journal %q", got)
		}
	})
}

// Why nothing was kept stands in the journal, so it outlives the daemon.
func TestWhyAConversationWasNotKept(t *testing.T) {
	for word, failed := range map[string]error{
		"secret": executors.SecretSaid{Why: "what was said holds what looks like a secret"},
		"failed": errors.New("the session cannot be read"),
	} {
		t.Run(word, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, _ := newConversations(t)
				defer run(d.world, l)()
				settle()
				d.talker.memoryErr = failed
				c, name := d.converse(l, "")
				if err := c.Close(d.ctx); err != nil {
					t.Fatal(err)
				}
				if got := d.told(); got[1] != name+" conversation.ended reel closed; not kept: "+word {
					t.Errorf("journal %q", got)
				}
			})
		})
	}
}

// The socket is gone whatever becomes of the agent, and what a killed daemon left is swept before a
// conversation may start.
func TestAConversationLeavesNoSocket(t *testing.T) {
	t.Run("not cleaned up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, _ := newConversations(t)
			defer run(d.world, l)()
			settle()
			if !slices.Contains(d.does.all(), "sweep sockets") {
				t.Fatalf("not swept: %q", d.does.all())
			}
			d.talker.closeErr = errors.New("one is left")
			c, name := d.converse(l, "")
			if err := c.Close(d.ctx); err == nil {
				t.Fatal("closed")
			}
			if !slices.Contains(d.does.all(), "shut "+name) {
				t.Errorf("the socket stays: %q", d.does.all())
			}
			if got := d.told(); got[1] != name+" conversation.ended reel not cleaned up" {
				t.Errorf("journal %q", got)
			}
		})
	})
	t.Run("a start that fails", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, _ := newConversations(t)
			defer run(d.world, l)()
			settle()
			d.talker.memory = []byte("first")
			c, first := d.converse(l, "")
			if err := c.Close(d.ctx); err != nil {
				t.Fatal(err)
			}
			d.talker.talkErr = errors.New("no token is saved")
			if _, err := l.Converse(d.ctx, d.project, "dialog-X", first, false); err == nil {
				t.Fatal("it started")
			}
			if !slices.Contains(d.does.all(), "shut dialog-X") {
				t.Errorf("the socket stays: %q", d.does.all())
			}
			// What the earlier one said stays with it.
			if _, ok := d.kept(l, first); !ok {
				t.Error("the earlier memory moved")
			}
			if got := d.told(); got[len(got)-1] != "dialog-X conversation.ended reel not started" {
				t.Errorf("journal %q", got)
			}
		})
	})
	t.Run("before the sweep", func(t *testing.T) {
		d, l, _ := newConversations(t)
		if _, err := l.Converse(d.ctx, d.project, "dialog-early", "", false); err == nil || !strings.Contains(err.Error(), "still starting") {
			t.Errorf("%v", err)
		}
	})
}

// Each way a conversation ends is what the journal says of it.
func TestAConversationEndsWithItsReason(t *testing.T) {
	for _, how := range []string{lead.EndLimit, lead.EndAlone, lead.EndStopped} {
		t.Run(how, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, _ := newConversations(t)
				defer run(d.world, l)()
				settle()
				c, name := d.converse(l, "")
				ender, ok := c.(interface {
					End(context.Context, string) error
				})
				if !ok {
					t.Fatal("a conversation cannot be told why it ends")
				}
				if err := ender.End(d.ctx, how); err != nil {
					t.Fatal(err)
				}
				if got := d.told(); got[len(got)-1] != name+" conversation.ended reel "+how {
					t.Errorf("journal %q", got)
				}
				// Once ended it stays so.
				if err := c.Close(d.ctx); err != nil || len(d.told()) != 2 {
					t.Errorf("%v %q", err, d.told())
				}
			})
		})
	}
}

// restarted is a daemon that starts over the same records and data folder.
func restarted(d *dialogs, l *lead.Leader) *lead.Leader {
	next := d.leader(d.store)
	next.Runtimes, next.Trees, next.Sandbox = l.Runtimes, l.Trees, l.Sandbox
	next.Data, next.Sockets, next.Program = l.Data, l.Sockets, l.Program
	return next
}

// What a killed daemon cut off keeps what was said, where the project keeps any, and its row offers to
// go on with it.
func TestACutOffConversationIsRemembered(t *testing.T) {
	for _, keeps := range []bool{true, false} {
		t.Run(fmt.Sprintf("keeps %v", keeps), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, _ := newConversations(t)
				if !keeps {
					if err := d.engine(d.store).SetConversations(d.ctx, d.project, nodes.NewConversation); err != nil {
						t.Fatal(err)
					}
				}
				stop := run(d.world, l)
				settle()
				_, name := d.converse(l, "")
				stop()
				d.talker.left, d.talker.remembered = []string{name}, []byte("cut off words")
				defer run(d.world, restarted(d, l))()
				settle()
				said, ok := d.kept(l, name)
				if ok != keeps || ok && !strings.HasSuffix(said, "cut off words") {
					t.Errorf("kept %v %q", ok, said)
				}
				if l.Kept(d.ctx, d.project, name) != keeps {
					t.Errorf("the page would offer to go on: %v", !keeps)
				}
			})
		})
	}
}

// A daemon that starts starts no conversation: the person goes on with one by a press.
func TestNothingStartsAfterTheSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		stop := run(d.world, l)
		settle()
		_, name := d.converse(l, "")
		stop()
		d.talker.left, d.talker.remembered = []string{name}, []byte("words")
		before := len(d.talker.talks)
		defer run(d.world, restarted(d, l))()
		settle()
		if len(d.talker.talks) != before {
			t.Errorf("%d conversations were started", len(d.talker.talks)-before)
		}
		if got := d.told(); len(got) != 1 {
			t.Errorf("journal %q", got)
		}
	})
}

// One conversation is gone on with once: a second press while the first one starts is refused.
func TestAConversationIsContinuedOnce(t *testing.T) {
	const refused = "It was continued in a later conversation."
	synctest.Test(t, func(t *testing.T) {
		d, l, _ := newConversations(t)
		stop := run(d.world, l)
		settle()
		d.talker.memory = []byte("first")
		c, first := d.converse(l, "")
		if err := c.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		// A start that fails holds nothing.
		d.talker.talkErr = errors.New("no token is saved")
		if _, err := l.Converse(d.ctx, d.project, "dialog-failed", first, false); err == nil {
			t.Fatal("it started")
		}
		d.talker.talkErr = nil
		gate := make(chan struct{})
		var once sync.Once
		d.talker.starting = func(context.Context) {
			held := false
			once.Do(func() { held = true })
			if held {
				<-gate
			}
		}
		done := make(chan error, 1)
		var one executors.Conversation
		go func() {
			var err error
			one, err = l.Converse(d.ctx, d.project, "dialog-one", first, false)
			done <- err
		}()
		synctest.Wait()
		if _, err := l.Converse(d.ctx, d.project, "dialog-two", first, false); err == nil || err.Error() != refused {
			t.Errorf("the second at once: %v", err)
		}
		close(gate)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := string(d.talker.talks[len(d.talker.talks)-1].Memory); got != "first" {
			t.Errorf("it goes on from %q", got)
		}
		// A page that was not read again is refused too.
		if _, err := l.Converse(d.ctx, d.project, "dialog-three", first, false); err == nil || err.Error() != refused {
			t.Errorf("a later one: %v", err)
		}
		if err := one.Close(d.ctx); err != nil {
			t.Fatal(err)
		}
		// The journal says it too: a daemon started anew refuses a page it did not read.
		stop()
		next := restarted(d, l)
		defer run(d.world, next)()
		settle()
		if _, err := next.Converse(d.ctx, d.project, "dialog-four", first, false); err == nil || err.Error() != refused {
			t.Errorf("after a restart: %v", err)
		}
	})
}

// A continuation is given what the earlier ones did, by ids and states alone, and starts without the
// file where it looks like a secret.
func TestAContinuationIsToldWhatWasDone(t *testing.T) {
	secretID := "sk-" + "ant-" + "abcdefghijklmnopqrst"
	for name, tt := range map[string]struct {
		task    string
		withers bool
	}{"ids and states": {"filed-one", false}, "a secret": {secretID, true}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, _ := newConversations(t)
				defer run(d.world, l)()
				settle()
				d.talker.memory = []byte("words")
				c, first := d.converse(l, "")
				if len(d.talker.talks[0].Files) != 0 {
					t.Errorf("a new conversation has files: %v", d.talker.talks[0].Files)
				}
				var made nodes.Run
				var proposed nodes.Proposal
				var err error
				if tt.withers {
					// No task of such a name can be filed through Reel, but the journal holds what Jig's files name.
					d.must(d.store.Write(d.ctx, func(tx nodes.Tx) error {
						return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: d.project, Task: tt.task}, Type: "task.filed",
							Actor: journal.Agent, Conversation: first, Client: lead.ConversationClient, Version: "reel-test", OccurredAt: time.Now()})
					}))
				} else {
					agent := nodes.As(d.ctx, journal.Who{Actor: journal.Agent, Conversation: first, Client: lead.ConversationClient})
					engine := d.engine(d.store)
					if err := engine.CreateTask(agent, d.project, nodes.NewTask{ID: tt.task, Title: "A title that stays out", Goal: "A goal that stays out.", Class: process.T1}); err != nil {
						t.Fatal(err)
					}
					made, err = engine.StartManual(agent, d.project, tt.task, head)
					if err != nil {
						t.Fatal(err)
					}
					proposed, err = engine.Propose(agent, nodes.Proposal{Project: d.project, Kind: nodes.ProposeCancel, Run: made.ID, Reason: "A reason that stays out."})
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := c.Close(d.ctx); err != nil {
					t.Fatal(err)
				}
				// Gone on with twice over: what the first one did is told to the third.
				middle, second := d.converse(l, first)
				if err := middle.Close(d.ctx); err != nil {
					t.Fatal(err)
				}
				third, _ := d.converse(l, second)
				talk := d.talker.talks[len(d.talker.talks)-1]
				said := third.(interface{ Opening() []string }).Opening()
				const notice = "What the earlier conversation did is not given to the agent: it looks like a secret."
				if tt.withers {
					if len(talk.Files) != 0 || !slices.Contains(said, notice) {
						t.Errorf("files %v, said %q", talk.Files, said)
					}
					return
				}
				if len(talk.Files) != 1 || talk.Files[0].Name != "before.md" || slices.Contains(said, notice) {
					t.Fatalf("files %v, said %q", talk.Files, said)
				}
				content := string(talk.Files[0].Content)
				for _, want := range []string{tt.task, made.ID, fmt.Sprintf("proposal %d", proposed.ID), "cancel_run", string(nodes.ProposalOpen), string(nodes.RunRunning)} {
					if !strings.Contains(content, want) {
						t.Errorf("before.md lacks %q:\n%s", want, content)
					}
				}
				for _, out := range []string{"stays out"} {
					if strings.Contains(content, out) {
						t.Errorf("before.md holds text of the task or proposal:\n%s", content)
					}
				}
				if !strings.Contains(string(process.Conversation()), "before.md") {
					t.Error("the instruction does not name before.md")
				}
			})
		})
	}
}
