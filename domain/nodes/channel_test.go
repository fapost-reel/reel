package nodes_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

var backend = external.ChannelPlace{ChannelPerson: external.ChannelPerson{Workspace: "T1", Team: "Acme", Person: "U1", As: "Olena"}, Channel: "C1", Name: "backend"}

// teamHarness is a harness whose runs send pull requests to be told of.
type teamHarness struct {
	*harness
	now *time.Time
}

func newTeam(t *testing.T) teamHarness {
	h := newHarness(t, nodes.Off)
	h.shipping()
	return teamHarness{h, h.clock()}
}

// sends has a new run of the task send the pull request of that number.
func (h teamHarness) sends(task string, number int) nodes.Run {
	h.Helper()
	if _, there := h.files[task]; !there {
		h.task(task)
	}
	r, err := h.engine.StartManual(h.ctx, h.project, task, "abc")
	h.must(err)
	for h.run(r.ID).Status == nodes.RunRunning {
		stage, _ := r.Route.Stage(h.node(r.ID).Stage)
		result := output(stage.Output)
		if stage.Output == artifacts.PullRequest {
			content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{URL: address(number), Number: number, Branch: "b", Commit: strings.Repeat("0", 40)})
			h.must(err)
			result.Artifact = content
		}
		h.end(r.ID, result)
	}
	return h.run(r.ID)
}

func address(number int) string { return fmt.Sprintf("https://example.invalid/pull/%d", number) }

func (h teamHarness) due() (out []string) {
	h.Helper()
	all, err := h.engine.MessagesDue(h.ctx, h.project)
	h.must(err)
	for _, d := range all {
		out = append(out, string(d.Moment)+" "+strings.TrimPrefix(d.Pull, "https://example.invalid/pull/"))
	}
	return out
}

// asks has every moment that is due be asked about.
func (h teamHarness) asks() {
	h.Helper()
	all, err := h.engine.MessagesDue(h.ctx, h.project)
	h.must(err)
	for _, d := range all {
		h.must(h.engine.AskMessage(h.ctx, d, backend, string(d.Moment)+" "+d.Pull))
	}
}

func (h teamHarness) talk(r nodes.Run) (t nodes.PullTalk) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { t, _, err = nodes.TalkOfRun(tx, r); return err }))
	return t
}

// open is the message that waits, the zero value for none.
func (h teamHarness) open(r nodes.Run) external.Message {
	h.Helper()
	if m := h.talk(r).Open(); m != nil {
		return *m
	}
	return external.Message{}
}

func (h teamHarness) begin(r nodes.Run) external.Message {
	h.Helper()
	m, err := h.engine.BeginMessage(h.ctx, r.ID, h.open(r).Seq, "a text", *h.now)
	h.must(err)
	return m
}

var arrived = external.MessageEnd{State: external.MessageSent, ID: "1.1", Link: "https://acme.example/1"}

// requested has the request for a review of a new pull request be sent.
func (h teamHarness) requested(task string, number int) nodes.Run {
	h.Helper()
	r := h.sends(task, number)
	h.asks()
	h.must(h.engine.EndMessage(h.ctx, r.ID, h.begin(r), arrived, false))
	return r
}

func TestEachMomentIsAskedAboutOnce(t *testing.T) {
	h := newTeam(t)
	old := h.sends("old", 1)
	*h.now = h.now.Add(25 * time.Hour)
	first := h.sends("a", 2)
	if got := h.due(); !slices.Equal(got, []string{"opened 2"}) {
		t.Fatalf("due: %q", got)
	}
	// Two looks saw the same moment.
	seen, err := h.engine.MessagesDue(h.ctx, h.project)
	h.must(err)
	for range 2 {
		h.must(h.engine.AskMessage(h.ctx, seen[0], backend, "look"))
	}
	if got := h.talk(first).All; len(got) != 1 || got[0].Text != "look" || got[0].Place != backend {
		t.Fatalf("asked: %+v", got)
	}
	// Another run that sent the same pull request asks nothing again, and sees the same question.
	second := h.sends("a", 2)
	if got := h.due(); got != nil || h.open(second).Seq != h.open(first).Seq {
		t.Errorf("due after another run: %q", got)
	}
	h.must(h.engine.Landed(h.ctx, first.ID, time.Time{}))
	if h.open(second).Seq != 0 {
		t.Error("a review is still asked for after the merge")
	}
	if got := h.due(); !slices.Equal(got, []string{"merged 2"}) {
		t.Errorf("due after the merge: %q", got)
	}
	h.asks()
	if m := h.open(first); m.Moment != external.MomentMerged || h.due() != nil {
		t.Errorf("asked after the merge: %+v, then due %q", m, h.due())
	}
	// By when Reel recorded it: the forge may date the merge long before.
	h.must(h.engine.Landed(h.ctx, old.ID, h.now.Add(-20*time.Hour)))
	if got := h.due(); !slices.Equal(got, []string{"merged 1"}) {
		t.Errorf("due: %q", got)
	}
	*h.now = h.now.Add(25 * time.Hour)
	if got := h.due(); got != nil {
		t.Errorf("due a day later: %q", got)
	}
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	closed := h.sends("c", 3)
	h.must(h.engine.Unwatch(h.ctx, closed.ID, "it was closed"))
	if got := h.due(); got != nil {
		t.Errorf("due of a closed one: %q", got)
	}
}

func TestFixesAreToldAfterAReviewAndAPush(t *testing.T) {
	at := func(minutes int) time.Time { return time.Date(2026, 12, 22, 12, minutes, 0, 0, time.UTC) }
	ira, bot := forge.Reviewer{Name: "ira", Kind: forge.ReviewerPerson}, forge.Reviewer{Name: "lint", Kind: forge.ReviewerBot}
	review := func(who forge.Reviewer, verdict forge.Verdict, minute int) forge.Review {
		return forge.Review{Who: who, Verdict: verdict, At: at(minute), Commit: "one"}
	}
	push := []forge.Push{{At: at(30), Before: "one", After: "two"}}
	again := []forge.Request{{Who: ira, At: at(40)}}
	for name, c := range map[string]struct {
		read forge.Reviews
		want []string
	}{
		"a review and a push":           {forge.Reviews{Reviews: []forge.Review{review(ira, forge.VerdictChanges, 10)}, Pushes: push}, []string{"fixed 1"}},
		"a review alone":                {forge.Reviews{Reviews: []forge.Review{review(ira, forge.VerdictChanges, 10)}}, nil},
		"a push after a bot":            {forge.Reviews{Reviews: []forge.Review{review(bot, forge.VerdictChanges, 10)}, Pushes: push}, nil},
		"asked again without a push":    {forge.Reviews{Reviews: []forge.Review{review(ira, forge.VerdictChanges, 10)}, Requests: again, Asked: []forge.Reviewer{ira}}, nil},
		"approved, then asked again":    {forge.Reviews{Reviews: []forge.Review{review(ira, forge.VerdictApproved, 10)}, Requests: again, Asked: []forge.Reviewer{ira}}, nil},
		"a push nobody reviewed before": {forge.Reviews{Pushes: push}, nil},
	} {
		h := newTeam(t)
		r := h.requested("a", 1)
		h.must(h.engine.RecordReviews(h.ctx, r.ID, c.read))
		if got := h.due(); !slices.Equal(got, c.want) {
			t.Errorf("%s: due %q, want %q", name, got, c.want)
		}
	}

	h := newTeam(t)
	r := h.sends("a", 1)
	h.asks()
	read := forge.Reviews{Reviews: []forge.Review{review(ira, forge.VerdictChanges, 10)}, Pushes: push}
	h.must(h.engine.RecordReviews(h.ctx, r.ID, read))
	if got := h.due(); got != nil {
		t.Errorf("due with no request sent: %q", got)
	}
	h.must(h.engine.EndMessage(h.ctx, r.ID, h.begin(r), arrived, false))
	h.asks()
	m := h.open(r)
	if m.Moment != external.MomentFixed || h.due() != nil {
		t.Fatalf("asked: %+v, then due %q", m, h.due())
	}
	if sent := h.begin(r); sent.Thread != arrived.ID {
		t.Errorf("the word about the fixes goes to the thread %q", sent.Thread)
	}
	// On its way, it is not replaced by the next.
	second := review(ira, forge.VerdictChanges, 50)
	second.Commit = "two"
	read.Reviews, read.Pushes = append(read.Reviews, second), append(read.Pushes, forge.Push{At: at(55), Before: "two", After: "three"})
	h.must(h.engine.RecordReviews(h.ctx, r.ID, read))
	if got := h.due(); got != nil {
		t.Errorf("due while a message is on its way: %q", got)
	}
	h.must(h.engine.EndMessage(h.ctx, r.ID, h.open(r), external.MessageEnd{State: external.MessageUnknown}, false))
	if got := h.due(); !slices.Equal(got, []string{"fixed 1"}) {
		t.Errorf("due after another review and push: %q", got)
	}
}

// The thread of a request is in its channel: an answer that is asked about for another one goes nowhere.
func TestAnAnswerGoesOnlyIntoTheChannelOfItsRequest(t *testing.T) {
	h := newTeam(t)
	r := h.requested("a", 1)
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	h.must(h.engine.RecordReviews(h.ctx, r.ID, forge.Reviews{
		Reviews: []forge.Review{{Who: forge.Reviewer{Name: "ira", Kind: forge.ReviewerPerson}, Verdict: forge.VerdictChanges, At: at, Commit: "one"}},
		Pushes:  []forge.Push{{At: at.Add(time.Hour), Before: "one", After: "two"}},
	}))
	due, err := h.engine.MessagesDue(h.ctx, h.project)
	h.must(err)
	other := backend
	other.Channel = "C2"
	h.must(h.engine.AskMessage(h.ctx, due[0], other, "fixed"))
	if _, err := h.engine.BeginMessage(h.ctx, r.ID, h.open(r).Seq, "fixed", *h.now); !refused(err) || h.open(r).State != external.MessageAsks {
		t.Errorf("%v, %+v", err, h.open(r))
	}
}

func TestAMessageGoesOnceAndOnAPersonsWord(t *testing.T) {
	h := newTeam(t)
	r := h.sends("a", 1)
	h.asks()
	seq := h.open(r).Seq
	begin := func(ctx context.Context, seq int64, text string) error {
		_, err := h.engine.BeginMessage(ctx, r.ID, seq, text, *h.now)
		return err
	}
	for name, err := range map[string]error{
		"an agent begins":         begin(h.agentCtx(), seq, "a text"),
		"an agent skips":          h.engine.SkipMessage(h.agentCtx(), r.ID, seq),
		"an old page":             begin(h.ctx, seq-1, "a text"),
		"no text":                 begin(h.ctx, seq, " \n"),
		"a long text":             begin(h.ctx, seq, strings.Repeat("a", 3001)),
		"what cannot be seen":     begin(h.ctx, seq, "a\x1b[31m"),
		"a secret":                begin(h.ctx, seq, "use xox"+"b-1234567890-abcDEF123456"),
		"an answer before a send": h.engine.AnswerMessage(h.ctx, r.ID, seq, true),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "abcDEF") {
			t.Errorf("%s: the refusal holds the secret: %v", name, err)
		}
	}
	if m := h.open(r); m.Seq != seq || m.State != external.MessageAsks {
		t.Fatalf("after the refusals: %+v", m)
	}
	first := h.begin(r)
	if err := begin(h.ctx, seq, "a text"); !refused(err) {
		t.Errorf("a second press: %v", err)
	}
	if err := h.engine.SkipMessage(h.ctx, r.ID, seq); !refused(err) {
		t.Errorf("skipped on its way: %v", err)
	}
	// Nobody knows: it does not go again before the person says that it did not arrive.
	h.must(h.engine.EndMessage(h.ctx, r.ID, first, external.MessageEnd{State: external.MessageUnknown, Why: "no answer"}, false))
	if err := begin(h.ctx, seq, "a text"); !refused(err) {
		t.Errorf("sent while nobody knows: %v", err)
	}
	if err := h.engine.AnswerMessage(h.agentCtx(), r.ID, seq, true); !refused(err) {
		t.Errorf("an agent answers: %v", err)
	}
	h.must(h.engine.AnswerMessage(h.ctx, r.ID, seq, false))
	second := h.begin(r)
	// The first is heard of once more: another was sent since.
	h.must(h.engine.EndMessage(h.ctx, r.ID, first, arrived, true))
	if m := h.open(r); m.State != external.MessageSending || m.Try != second.Try {
		t.Errorf("a late end of an earlier sending: %+v", m)
	}
	h.must(h.engine.EndMessage(h.ctx, r.ID, second, external.MessageEnd{State: external.MessageFailed, Why: "no channel"}, false))
	// A late answer says that it did arrive.
	h.must(h.engine.EndMessage(h.ctx, r.ID, second, arrived, false))
	h.must(h.engine.EndMessage(h.ctx, r.ID, second, external.MessageEnd{State: external.MessageFailed}, false))
	if got := h.talk(r).Request(); got == nil || got.Link != arrived.Link || h.open(r).Seq != 0 {
		t.Errorf("at the end: %+v", h.talk(r).All)
	}
}

func TestTheMergeEndsARequestAndNotItsEnd(t *testing.T) {
	h := newTeam(t)
	r := h.sends("a", 1)
	h.asks()
	seq := h.open(r).Seq
	h.must(h.engine.Landed(h.ctx, r.ID, time.Time{}))
	if _, err := h.engine.BeginMessage(h.ctx, r.ID, seq, "a text", *h.now); !refused(err) {
		t.Errorf("a review is asked for after the merge: %v", err)
	}

	// Merged between the press and the end: what became of it is recorded though another question is open.
	h = newTeam(t)
	r = h.sends("a", 1)
	h.asks()
	m := h.begin(r)
	h.must(h.engine.Landed(h.ctx, r.ID, time.Time{}))
	h.must(h.engine.EndMessage(h.ctx, r.ID, m, external.MessageEnd{State: external.MessageUnknown}, false))
	h.asks()
	if got := h.open(r); got.Moment != external.MomentMerged {
		t.Fatalf("after the merge: %+v", got)
	}
	h.must(h.engine.EndMessage(h.ctx, r.ID, m, arrived, true))
	if got := h.talk(r).All; got[0].State != external.MessageSent || h.open(r).Moment != external.MomentMerged {
		t.Errorf("found later: %+v", got)
	}

	// By the person's word alone no thread is known, so nothing is said in it.
	h = newTeam(t)
	r = h.sends("a", 1)
	h.asks()
	h.must(h.engine.EndMessage(h.ctx, r.ID, h.begin(r), external.MessageEnd{State: external.MessageUnknown}, false))
	h.must(h.engine.AnswerMessage(h.ctx, r.ID, h.open(r).Seq, true))
	if t1 := h.talk(r); t1.Request() != nil || t1.Open() != nil || t1.All[0].State != external.MessageSent {
		t.Errorf("by the person's word: %+v", t1.All)
	}
}

// The person is told of a question and, once a day, of a channel that cannot be read; the run did not move by it.
func TestThePersonIsToldOfTheTeamsChannel(t *testing.T) {
	h := newTeam(t)
	r := h.sends("a", 1)
	h.listen()
	moved := func() string {
		var kind string
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			last, err := nodes.LastMove(tx, r.ID)
			if len(last) > 0 {
				kind = last[0].Type
			}
			return err
		}))
		return kind
	}
	before := moved()
	h.asks()
	if got := moved(); got != before {
		t.Errorf("the run moved by a question: %s", got)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || !strings.Contains(got[0], "A message to the team waits for your yes") || strings.Contains(got[0], "backend") {
		t.Errorf("told: %q", got)
	}
	for _, request := range []string{"8F2A:01", "77C0:5D"} {
		h.must(h.engine.ChannelUnread(h.ctx, r.ID, external.MessageRecord{Why: "it is archived: request " + request}))
	}
	if n := len(h.said(external.ChannelUnread)); n != 1 {
		t.Errorf("one reason is written %d times", n)
	}
	h.must(h.engine.ChannelUnread(h.ctx, r.ID, external.MessageRecord{Why: "you are not in it"}))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || !strings.Contains(got[0], "cannot be used or read") {
		t.Errorf("told of the channel: %q", got)
	}
	if got := h.talk(r); got.Unread != "you are not in it" {
		t.Errorf("unread: %q", got.Unread)
	}
	for _, want := range []bool{true, false} {
		if news, err := h.engine.HearTeam(h.ctx, r.ID, external.Heard{Replies: 1, Last: *h.now}); err != nil || news != want {
			t.Errorf("news %v, want %v, %v", news, want, err)
		}
	}
	if got := h.talk(r); got.Unread != "" || got.Heard.Replies != 1 {
		t.Errorf("heard: %+v", got)
	}
}

// Two reasons about two things stand side by side: neither is written again for the other, and a reading of the thread
// that has nothing new ends its own alone, without a word of an answer.
func TestAReasonIsWrittenOnceForWhatItIsAbout(t *testing.T) {
	h := newTeam(t)
	r := h.requested("a", 1)
	fixed := external.MessageRecord{Moment: external.MomentFixed, Why: "you are not in it"}
	thread := external.MessageRecord{Why: "it is archived"}
	hear := func() {
		t.Helper()
		if news, err := h.engine.HearTeam(h.ctx, r.ID, external.Heard{}); err != nil || news {
			t.Errorf("news %v, %v", news, err)
		}
	}
	count := func(kind string) int { return len(h.said(kind)) }
	if h.talk(r).Read {
		t.Error("read before it was")
	}
	for range 3 {
		h.must(h.engine.ChannelUnread(h.ctx, r.ID, fixed))
		h.must(h.engine.ChannelUnread(h.ctx, r.ID, thread))
	}
	if n := count(external.ChannelUnread); n != 2 || h.talk(r).Unread != thread.Why {
		t.Fatalf("written %d times, %q", n, h.talk(r).Unread)
	}
	for range 3 {
		hear()
	}
	if n := count(external.ChannelHeard); n != 1 || h.talk(r).Unread != fixed.Why {
		t.Errorf("heard %d times, %q", n, h.talk(r).Unread)
	}
	if t1 := h.talk(r); !t1.Read || t1.Heard.Replies != 0 {
		t.Errorf("read: %+v", t1)
	}
	if e := h.said(external.ChannelHeard)[0]; external.MessageSaid(e) != "" {
		t.Errorf("an answer is told of: %q", external.MessageSaid(e))
	}
}

// The end of a reason is written once and told to nobody, whatever other reason stands. It keeps no later one from
// being told.
func TestTheEndOfAReasonIsNoNews(t *testing.T) {
	h := newTeam(t)
	r := h.requested("a", 1)
	h.listen()
	fixed := external.MessageRecord{Moment: external.MomentFixed, Why: "you are not in it"}
	over := external.MessageRecord{Moment: external.MomentFixed}
	h.must(h.engine.ChannelUnread(h.ctx, r.ID, over))
	h.must(h.engine.ChannelUnread(h.ctx, r.ID, external.MessageRecord{Why: "it is archived"}))
	h.must(h.engine.ChannelUnread(h.ctx, r.ID, fixed))
	h.heard(nodes.ChannelMac)
	h.goes(25 * time.Hour)
	for range 2 {
		h.must(h.engine.ChannelUnread(h.ctx, r.ID, over))
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("told: %q", got)
	}
	if n := len(h.said(external.ChannelUnread)); n != 3 || h.talk(r).Unread != "it is archived" {
		t.Errorf("written %d times, %q", n, h.talk(r).Unread)
	}
	h.goes(time.Hour)
	h.must(h.engine.ChannelUnread(h.ctx, r.ID, fixed))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 {
		t.Errorf("told of the next: %q", got)
	}
}

// A pull request that a person has looked at again after it was closed is open, a merged one never is.
func TestAPullRequestLookedAtAgainIsTalkedAbout(t *testing.T) {
	h := newTeam(t)
	r := h.sends("a", 1)
	h.asks()
	event := func(run nodes.Run, kind, reason string) {
		t.Helper()
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID}, Type: kind,
				Actor: journal.Reel, Reason: reason, Version: "t", OccurredAt: *h.now, RecordedAt: *h.now})
		}))
	}
	event(r, nodes.PullUnwatched, "it was closed")
	if h.open(r).Seq != 0 || !h.talk(r).Ended {
		t.Fatalf("closed: %+v", h.talk(r))
	}
	event(r, nodes.PullAgain, "")
	if h.open(r).Moment != external.MomentOpened || h.talk(r).Ended {
		t.Errorf("looked at again: %+v", h.talk(r))
	}
	event(r, nodes.PullUnwatched, "it was closed")
	if !h.talk(r).Ended {
		t.Error("closed once more, and it is open")
	}
	// Another run that finds it open sends it again.
	if again := h.sends("a", 1); h.talk(again).Ended {
		t.Error("sent again, and it is closed")
	}
	h.must(h.engine.Landed(h.ctx, r.ID, time.Time{}))
	event(r, nodes.PullAgain, "")
	if t1 := h.talk(r); !t1.Ended || t1.Merged.IsZero() {
		t.Errorf("after the merge: %+v", t1)
	}
}
