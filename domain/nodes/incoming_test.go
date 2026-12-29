package nodes_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

var (
	ourForge   = external.IncomingSource{Kind: external.SourceForge, Name: "github.com/o/r olena"}
	ourChannel = external.IncomingSource{Kind: external.SourceChannel, Name: "T1 C1 U1"}
)

// toReview is a request of the pull request with the number, that waits since then.
func toReview(number int, state external.State, since time.Time) external.Incoming {
	return external.Incoming{Pull: fmt.Sprintf("https://github.com/o/r/pull/%d", number), Number: number, Title: "Change", Author: "ada", As: "olena", State: state, Since: since}
}

// goes sets the clock on.
func (h *harness) goes(d time.Duration) time.Time {
	now := h.engine.Now().Add(d)
	h.engine.Now = func() time.Time { return now }
	return now
}

// requests are the events about them, in short.
func (h *harness) requests() (out []string) {
	h.Helper()
	for _, e := range h.events() {
		if e.Type != external.IncomingRequest {
			continue
		}
		in, err := external.ReadIncoming(e)
		h.must(err)
		word := fmt.Sprintf("%d %s", in.Number, in.State)
		if in.Quiet {
			word += " quiet"
		}
		out = append(out, strings.TrimSpace(word))
	}
	return out
}

// watching is a harness with every message on, whose sources were read once.
func watching(t *testing.T) *harness {
	h := newHarness(t, nodes.Off)
	h.listen()
	h.must(h.engine.SetNotify(h.ctx, nodes.NotifyMac, true))
	h.must(h.engine.SetNotify(h.ctx, nodes.NotifyAutopilot, true))
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourForge))
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourChannel))
	return h
}

func (h *harness) keep(in external.Incoming) {
	h.Helper()
	h.must(h.engine.RecordIncoming(h.ctx, h.project, in))
}

func TestARequestIsToldOnceAndOnTheMacAlone(t *testing.T) {
	h := watching(t)
	now := h.goes(time.Hour)
	told := func(want ...string) {
		t.Helper()
		if got := h.heard(nodes.ChannelMac); len(got) != len(want) {
			t.Fatalf("told %q, want %q", got, want)
		} else {
			for i := range want {
				if !strings.HasSuffix(got[i], "app\n"+want[i]) {
					t.Errorf("told %q, want %q", got[i], want[i])
				}
			}
		}
		if got := h.heard(nodes.ChannelTelegram); len(got) != 0 {
			t.Errorf("a request left the Mac: %q", got)
		}
	}
	h.keep(toReview(7, external.New, now))
	told("ada asks for your review: #7 Change")
	h.keep(toReview(7, external.New, now))
	told()

	reviewed := func(state external.State, at time.Time) external.Incoming {
		in := toReview(7, state, h.engine.Now())
		in.Reviewed = at
		return in
	}
	first := h.goes(time.Hour)
	h.keep(reviewed(external.Author, first))
	told()
	h.goes(time.Hour)
	h.keep(reviewed(external.FollowUp, first))
	told("Back for your review: #7 Change, by ada")
	// The pushes cannot be read for a moment: what is known stands.
	unread := reviewed("", first)
	unread.Unread = "the pushes are not shown"
	h.keep(unread)
	// Neither does a pull request nobody can read any more take its state away.
	unread.Reviewed = time.Time{}
	h.keep(unread)
	h.keep(reviewed(external.FollowUp, first))
	told()
	// The person reviewed and the author pushed between two looks.
	second := h.goes(time.Hour)
	h.goes(time.Minute)
	h.keep(reviewed(external.FollowUp, second))
	told("Back for your review: #7 Change, by ada")
	h.keep(reviewed(external.Done, second))
	told()
	if got, want := h.requests(), []string{"7 new", "7 author", "7 follow_up", "7 follow_up", "7 done"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// What was told is written under a kind of its own, which going back to an older build passes over.
	if told, other := len(h.said(external.IncomingTold)), len(h.said(nodes.NoticeEnded)); told != 3 || other != 0 {
		t.Errorf("%d and %d ends of messages", told, other)
	}
}

func TestAStateNobodyKnewIsToldOnceItIsRead(t *testing.T) {
	h := watching(t)
	now := h.goes(time.Hour)
	in := toReview(7, "", time.Time{})
	in.Unread, in.Reviewed = "the pushes are not shown", now
	h.keep(in)
	h.keep(in)
	in.State, in.Unread, in.Since = external.FollowUp, "", now
	h.keep(in)
	if got := h.requests(); !slices.Equal(got, []string{"7", "7 follow_up"}) {
		t.Errorf("%q", got)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 1 {
		t.Errorf("told %q", got)
	}
}

func TestWhatWasAnsweredBeforeTheMessageIsNotTold(t *testing.T) {
	h := watching(t)
	now := h.goes(time.Hour)
	h.keep(toReview(7, external.New, now))
	h.selected()
	answered := toReview(7, external.Author, now)
	answered.Reviewed = now
	h.keep(answered)
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("told %q", got)
	}
	// One that is first seen when it is over is no request.
	h.keep(toReview(8, external.Done, time.Time{}))
	if got := h.requests(); !slices.Equal(got, []string{"7 new", "7 author"}) {
		t.Errorf("%q", got)
	}
}

func TestTheFirstLookAtASourceIsQuietAboutWhatIsOld(t *testing.T) {
	h := watching(t)
	start := h.engine.Now()
	h.keep(toReview(1, external.New, start.Add(-25*time.Hour)))
	h.keep(toReview(2, external.New, start.Add(-23*time.Hour)))
	// Nobody knows since when: it is told rather than not.
	h.keep(toReview(3, external.New, time.Time{}))
	// The Mac was off for two days: what came then is told, what was there before is not, however late it is found.
	monday := h.goes(60 * time.Hour)
	h.keep(toReview(4, external.New, monday.Add(-50*time.Hour)))
	h.keep(toReview(5, external.New, start.Add(-30*time.Hour)))
	want := []string{"1 new quiet", "2 new", "3 new", "4 new", "5 new quiet"}
	if got := h.requests(); !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || !strings.Contains(got[0], "#4") {
		t.Errorf("told %q", got)
	}

	// Another account is another source, and so is another channel.
	other := ourForge
	other.Name = "github.com/o/r taras"
	h.must(h.engine.IncomingRead(h.ctx, h.project, other))
	old := toReview(1, external.New, monday.Add(-30*time.Hour))
	old.As = "taras"
	h.keep(old)
	named := toReview(6, external.New, monday.Add(-30*time.Hour))
	named.Mention = &external.Mention{At: named.Since}
	h.keep(named)
	room := ourChannel
	room.Name = "T1 C2 U1"
	h.must(h.engine.IncomingRead(h.ctx, h.project, room))
	named.Pull, named.Number = "https://github.com/o/r/pull/7", 7
	h.keep(named)
	want = append(want, "1 new quiet", "6 new", "7 new quiet")
	if got := h.requests(); !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}

	// A project that comes back after a while is looked at for the first time again.
	h.must(h.engine.DisconnectProject(h.ctx, h.project))
	back := h.goes(30 * 24 * time.Hour)
	_, err := h.engine.AddProject(h.ctx, "/work/app")
	h.must(err)
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourForge))
	h.keep(toReview(8, external.New, back.Add(-20*24*time.Hour)))
	h.keep(toReview(9, external.New, back))
	if got := h.requests(); !slices.Equal(got[len(want):], []string{"8 new quiet", "9 new"}) {
		t.Errorf("%q", got)
	}
}

func TestTwoFoldersOfARepositoryKeepOneRequest(t *testing.T) {
	h := watching(t)
	second, err := h.engine.AddProject(h.ctx, "/work/copy")
	h.must(err)
	h.must(h.engine.IncomingRead(h.ctx, second.ID, ourForge))
	now := h.goes(time.Hour)
	h.keep(toReview(7, external.New, now))
	h.must(h.engine.RecordIncoming(h.ctx, second.ID, toReview(7, external.New, now)))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 {
		t.Errorf("told %q", got)
	}
	// The folder it stands under goes: the other one takes it over, and says nothing.
	h.must(h.engine.DisconnectProject(h.ctx, h.project))
	if err := h.engine.RecordIncoming(h.ctx, h.project, toReview(8, external.New, now)); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a disconnected project took a request: %v", err)
	}
	if err := h.engine.IncomingRead(h.ctx, h.project, ourChannel); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a disconnected project took a look: %v", err)
	}
	h.must(h.engine.RecordIncoming(h.ctx, second.ID, toReview(7, external.New, now)))
	if got := h.requests(); !slices.Equal(got, []string{"7 new", "7 new quiet"}) {
		t.Errorf("%q", got)
	}
	var kept []external.KeptIncoming
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { kept, err = nodes.IncomingOf(tx); return err }))
	if len(kept) != 1 || kept[0].Project != second.ID {
		t.Errorf("%+v", kept)
	}
	back := toReview(7, external.FollowUp, now)
	back.Reviewed = now
	h.must(h.engine.RecordIncoming(h.ctx, second.ID, back))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || !strings.Contains(got[0], "copy") {
		t.Errorf("told %q", got)
	}
}

func TestWhatOthersWroteIsKeptWithoutSecretsAndPaths(t *testing.T) {
	h := watching(t)
	in := toReview(7, external.New, h.goes(time.Hour))
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	in.Title, in.Author = "Fix "+secret+"\n\x07in /Users/olena/notes "+strings.Repeat("long ", 100), "ada\nlovelace"
	h.keep(in)
	e := h.said(external.IncomingRequest)[0]
	kept, err := external.ReadIncoming(e)
	h.must(err)
	if strings.Contains(e.Reason, secret) || strings.Contains(e.Reason, "olena/notes") || strings.ContainsAny(kept.Title, "\n\x07") || len(kept.Title) > 300 || kept.Author != "ada lovelace" {
		t.Errorf("%s", e.Reason)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || strings.Contains(got[0], secret) {
		t.Errorf("told %q", got)
	}
}

func TestASourceIsNotedWhenThatChanges(t *testing.T) {
	h := watching(t)
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourForge))
	silent := ourChannel
	silent.Why = "Slack does not answer in /Users/olena/x"
	h.must(h.engine.IncomingUnread(h.ctx, h.project, silent))
	h.must(h.engine.IncomingUnread(h.ctx, h.project, silent))
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourForge))
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourChannel))
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourChannel))
	var got []string
	for _, e := range h.events() {
		if e.Type == external.IncomingRead || e.Type == external.IncomingUnread {
			s, err := external.ReadSource(e)
			h.must(err)
			if strings.Contains(s.Why, "olena") {
				t.Errorf("%q", s.Why)
			}
			got = append(got, e.Type+" "+s.Kind)
		}
	}
	if want := []string{"incoming.read forge", "incoming.read channel", "incoming.unread channel", "incoming.read channel"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// The same reason with another number is no news, another code is, and so is another account.
	for _, why := range []string{"olena1 waits: 502 request 8F2A:01", "olena1 waits: 502 request 77C0:5D", "olena1 waits: 503 request 77C0:5D", "olena2 waits: 503 request 77C0:5D"} {
		silent.Why = why
		h.must(h.engine.IncomingUnread(h.ctx, h.project, silent))
	}
	if n := len(h.said(external.IncomingUnread)); n != 4 {
		t.Errorf("%d reasons are written, want one before and three", n)
	}
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourChannel))
	// A long silence is no first look: what came meanwhile is told.
	h.goes(60 * time.Hour)
	in := toReview(7, external.New, h.engine.Now().Add(-40*time.Hour))
	in.Mention = &external.Mention{At: in.Since}
	h.keep(in)
	if got := h.requests(); !slices.Equal(got, []string{"7 new"}) {
		t.Errorf("%q", got)
	}
}

func TestARequestThatCannotBeReadIsNotedOnceForAReason(t *testing.T) {
	h := watching(t)
	in := toReview(7, "", time.Time{})
	for _, why := range []string{"GitHub failed: 502 request 8F2A:01", "GitHub failed: 502 request 77C0:5D", "GitHub failed: 500 request 77C0:5D"} {
		in.Unread = why
		h.keep(in)
	}
	if n := len(h.said(external.IncomingRequest)); n != 2 {
		t.Errorf("%d are written for two reasons", n)
	}
}

func TestARequestIsFoundByItsEvent(t *testing.T) {
	h := watching(t)
	h.keep(toReview(7, external.New, h.engine.Now()))
	seq := h.said(external.IncomingRequest)[0].Seq
	at := func(project string, seq int64) (in external.Incoming, err error) {
		err = h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { in, err = nodes.IncomingAt(tx, project, seq); return err })
		return in, err
	}
	if in, err := at(h.project, seq); err != nil || in.Number != 7 {
		t.Errorf("%+v %v", in, err)
	}
	other, err := h.engine.AddProject(h.ctx, "/work/other")
	h.must(err)
	for name, c := range map[string]struct {
		project string
		seq     int64
	}{"of another project": {other.ID, seq}, "another event": {h.project, seq - 1}, "none": {h.project, 9999}, "before all": {h.project, 0}, "a number below": {h.project, -5}} {
		if in, err := at(c.project, c.seq); !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: %+v %v", name, in, err)
		}
	}
}

// The page of a project has the requests of its repository, whichever folder of it they stand under, and of the
// account in use alone.
func TestTheRequestsOfARepositoryAreThoseOfAnyOfItsFolders(t *testing.T) {
	h := watching(t)
	add := func(path, source string) string {
		t.Helper()
		p, err := h.engine.AddProject(h.ctx, path)
		h.must(err)
		h.must(h.engine.IncomingRead(h.ctx, p.ID, external.IncomingSource{Kind: external.SourceForge, Name: source}))
		return p.ID
	}
	second, other := add("/work/copy", "GitHub.com/O/r Olena"), add("/work/other", "github.com/o/two olena")
	now := h.goes(time.Hour)
	put := func(project, repository string, number int, as string) {
		t.Helper()
		in := toReview(number, external.New, now)
		in.As, in.Pull = as, fmt.Sprintf("https://github.com/%s/pull/%d", repository, number)
		h.must(h.engine.RecordIncoming(h.ctx, project, in))
	}
	put(second, "o/r", 7, "olena")
	put(h.project, "o/r", 8, "olena")
	put(other, "o/two", 9, "olena")
	put(h.project, "o/r", 10, "petro")
	// The forge gives the new name of a repository that was renamed.
	put(other, "o/renamed", 11, "olena")
	read := func(project string) (out nodes.Requests, numbers []int) {
		t.Helper()
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			p, err := tx.Project(project)
			if err != nil {
				return err
			}
			out, err = nodes.IncomingHere(tx, p)
			return err
		}))
		for _, k := range out.Known {
			numbers = append(numbers, k.Number)
		}
		return out, numbers
	}
	for project, want := range map[string][]int{h.project: {7, 8}, second: {7, 8}, other: {9, 11}} {
		if _, got := read(project); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", project, got, want)
		}
	}
	// Another origin is another repository, and what was asked in the one before is not of this folder any more.
	h.must(h.engine.IncomingRead(h.ctx, other, ourForge))
	if _, got := read(other); !slices.Equal(got, []int{7, 8}) {
		t.Errorf("of another origin: %v", got)
	}
	// The account the person chose goes before the one the forge was read as.
	h.must(h.engine.SetAccount(h.ctx, h.project, "Petro"))
	if out, got := read(h.project); !slices.Equal(got, []int{10}) || out.Forge.Name != "" {
		t.Errorf("of the other account: %v, and it was read as %q", got, out.Forge.Name)
	}
	h.must(h.engine.SetAccount(h.ctx, h.project, "olena"))

	// A forge that is not read any more names no repository; the one it was read as stands, and the silence is as old as
	// its first word.
	since := h.goes(time.Hour)
	silent := external.IncomingSource{Kind: external.SourceForge, Why: "the token is not taken"}
	h.must(h.engine.IncomingUnread(h.ctx, h.project, silent))
	h.goes(time.Hour)
	silent.Why = "nobody is signed in"
	h.must(h.engine.IncomingUnread(h.ctx, h.project, silent))
	got, numbers := read(h.project)
	if !slices.Equal(numbers, []int{7, 8}) || !got.Forge.Unread.Equal(since) || got.Forge.Last.Why != silent.Why || !got.Channel.Unread.IsZero() || got.Channel.Event != external.IncomingRead {
		t.Errorf("%v %+v", numbers, got)
	}
	h.must(h.engine.IncomingRead(h.ctx, h.project, ourForge))
	if got, _ := read(h.project); !got.Forge.Unread.IsZero() {
		t.Errorf("read again: %+v", got.Forge)
	}
	// Nobody has looked since the folder was connected again: only what stands under it is known to be its own.
	h.must(h.engine.DisconnectProject(h.ctx, h.project))
	_, err := h.engine.AddProject(h.ctx, "/work/app")
	h.must(err)
	if got, numbers := read(h.project); got.Forge.Event != "" || slices.Contains(numbers, 7) {
		t.Errorf("before the first look: %v %+v", numbers, got.Forge)
	}
}
