package lead_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	c, err := l.Converse(d.ctx, d.project, name, previous)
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
			if _, err := l.Converse(d.ctx, d.project, "dialog-X", first); err == nil {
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
		if _, err := l.Converse(d.ctx, d.project, "dialog-early", ""); err == nil || !strings.Contains(err.Error(), "still starting") {
			t.Errorf("%v", err)
		}
	})
}
