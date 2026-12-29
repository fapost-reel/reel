package lead_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

const pulls = "https://github.com/owner/name/pull/"

var me = forge.Reviewer{Name: "olena", Kind: forge.ReviewerPerson}

// desk stands for a forge with several pull requests. Like GitHub it finds who is asked by name and who reviewed an
// open one, shows a number whether it is open or not, and knows of no other repository.
type desk struct {
	*outbox
	mu    sync.Mutex
	pulls map[int]*forge.Reviews
	// late is a search that finds nothing yet, down what every question fails with, hidden what one pull request does.
	late   bool
	down   error
	hidden map[int]error
	// during is what happens while it is asked who is.
	during func()
	// asked are the addresses of each look, read the pull requests whose reviews were read, as whom.
	asked [][]string
	read  []string
}

func (d *desk) set(change func(*desk)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change(d)
}

func (d *desk) Asked(_ context.Context, _, account string, addresses []string) (forge.Found, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, addresses)
	if d.during != nil {
		d.during()
	}
	if d.down != nil {
		return forge.Found{}, d.down
	}
	// The only account known is taken where the project names none.
	out := forge.Found{Repository: forge.Repository{Host: "github.com", Owner: "owner", Name: "name"}, Account: cmp.Or(account, "olena"), Numbers: map[string]int{}}
	for _, address := range addresses {
		if rest, ours := strings.CutPrefix(address, pulls); ours {
			digits, _, _ := strings.Cut(rest, "/")
			if n, err := strconv.Atoi(digits); err == nil {
				out.Numbers[address] = n
			}
		}
	}
	for n, r := range d.pulls {
		mine := func(w forge.Reviewer) bool { return w.Kind == forge.ReviewerPerson && w.Name == out.Account }
		found := !d.late && r.Ended.IsZero() && (slices.ContainsFunc(r.Asked, mine) || slices.ContainsFunc(r.Reviews, func(v forge.Review) bool { return mine(v.Who) }))
		for _, number := range out.Numbers {
			found = found || number == n
		}
		if found {
			out.Pulls = append(out.Pulls, forge.Asked{PullRequest: forge.PullRequest{URL: pulls + strconv.Itoa(n), Number: n}, Title: "Change " + strconv.Itoa(n), Mark: fmt.Sprintf("%+v", *r)})
		}
	}
	return out, nil
}

func (d *desk) Reviews(_ context.Context, _, account string, pull artifacts.PullRequestContent) (forge.Reviews, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.read = append(d.read, account+" "+strconv.Itoa(pull.Number))
	if err := cmp.Or(d.down, d.hidden[pull.Number]); err != nil {
		return forge.Reviews{}, err
	}
	if d.pulls[pull.Number] == nil || pull.URL != pulls+strconv.Itoa(pull.Number) {
		return forge.Reviews{}, fault{executors.Configuration}
	}
	return *d.pulls[pull.Number], nil
}

// requested is a world whose forge and channel are asked, with a phone that is told.
type requested struct {
	told
	desk  *desk
	phone *phone
}

func newRequested(t *testing.T) requested {
	d := newTold(t)
	r := requested{told: d, desk: &desk{outbox: d.outbox, pulls: map[int]*forge.Reviews{}, hidden: map[int]error{}}, phone: &phone{}}
	d.must(d.Engine.SetAccount(d.ctx, d.project, "olena"))
	r.Leader = r.again()
	return r
}

// again is the same world under a new daemon.
func (r requested) again() *lead.Leader {
	l := r.world.leader(r.store)
	l.Channel, l.ChannelSource, l.Keys, l.Keeper, l.Bases = r.room, r.told, r.keys, r.keys, r.bases
	l.Outbox, l.Desktop, l.Page = r.desk, r.phone, "http://reel.localhost:4000"
	return l
}

// asks puts up a pull request that asks for the person's review now.
func (r requested) asks(n int) {
	r.desk.set(func(d *desk) {
		d.pulls[n] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}, Asked: []forge.Reviewer{me}, Requests: []forge.Request{{Who: me, At: time.Now()}}}
	})
}

// names has Taras name the person in the channel with these addresses.
func (r requested) names(addresses ...string) {
	r.room.set(func(c *room) {
		c.land("U2", "", "a word")
		last := &c.said[len(c.said)-1]
		last.names, last.Asks = "U1", addresses
	})
}

// kept is what the events say, in short; a mention is marked by a @.
func (r requested) kept() (out []string) {
	r.t.Helper()
	r.read(func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Types: []string{external.IncomingEvents}})
		for _, e := range events {
			switch e.Type {
			case external.IncomingRequest:
				in, err := external.ReadIncoming(e)
				if err != nil {
					return err
				}
				word := strconv.Itoa(in.Number) + " " + cmp.Or(string(in.State), "?"+in.Unread)
				if in.Mention != nil {
					word += " @"
				}
				out = append(out, word)
			case external.IncomingUnread:
				s, err := external.ReadSource(e)
				if err != nil {
					return err
				}
				out = append(out, "no "+s.Kind+": "+s.Why)
			}
		}
		return err
	})
	return out
}

func (r requested) keeps(want ...string) {
	r.t.Helper()
	if got := r.kept(); !slices.Equal(got, want) {
		r.t.Fatalf("kept %q, want %q", got, want)
	}
}

// held are the requests the connected projects know.
func (r requested) held() (out []external.KeptIncoming) {
	r.t.Helper()
	r.read(func(tx nodes.Tx) (err error) { out, err = nodes.IncomingOf(tx); return err })
	return out
}

func (r requested) shown() (out []string) {
	r.phone.mu.Lock()
	defer r.phone.mu.Unlock()
	for _, a := range r.phone.shown {
		out = append(out, a.Body)
	}
	return out
}

func (r requested) waits(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestARequestReachesThePersonAndItsPullRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		stop := run(r.world, r.Leader)
		settle()
		r.asks(7)
		r.waits(6 * time.Minute)
		r.keeps("7 new")
		if got := r.shown(); !slices.Equal(got, []string{"ada asks for your review: #7 Change 7"}) {
			t.Fatalf("shown %q", got)
		}
		var seq int64
		r.read(func(tx nodes.Tx) error {
			list, err := nodes.IncomingOf(tx)
			seq = list[0].Seq
			return err
		})
		if got, want := r.phone.shown[0].URL, fmt.Sprintf("http://reel.localhost:4000/projects/%s/requests/%d", r.project, seq); got != want {
			t.Errorf("leads to %s, not %s", got, want)
		}
		// One that did not change is not read at every look, and yet once an hour.
		r.desk.set(func(d *desk) { d.read = nil })
		r.waits(40 * time.Minute)
		if len(r.desk.read) != 0 {
			t.Errorf("read %q", r.desk.read)
		}
		r.waits(30 * time.Minute)
		if len(r.desk.read) != 1 {
			t.Errorf("after an hour %q", r.desk.read)
		}
		stop()

		// A restart tells nothing again.
		defer run(r.world, r.again())()
		settle()
		r.keeps("7 new")
		r.desk.set(func(d *desk) {
			p := *d.pulls[7]
			p.Asked, p.Reviews = nil, []forge.Review{{Who: me, At: time.Now(), Verdict: forge.VerdictChanges, Commit: "a"}}
			p.Pushes = []forge.Push{{At: time.Now().Add(time.Minute), Before: "a", After: "b"}}
			d.pulls[7] = &p
		})
		settle()
		r.keeps("7 new", "7 follow_up")
		if got := r.shown(); len(got) != 2 || got[1] != "Back for your review: #7 Change 7, by ada" {
			t.Errorf("shown %q", got)
		}
	})
}

// What the search does not find is no request that was taken back: the known ones are asked by their number.
func TestARequestTheSearchLosesStands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.asks(7)
		defer run(r.world, r.Leader)()
		settle()
		r.desk.set(func(d *desk) { d.late = true })
		r.waits(3 * time.Hour)
		r.keeps("7 new")
		r.desk.set(func(d *desk) { p := *d.pulls[7]; p.Ended = time.Now(); d.pulls[7] = &p })
		settle()
		r.keeps("7 new", "7 done")
		// One that is over is asked about no more.
		r.desk.set(func(d *desk) { d.asked, d.read = nil, nil })
		r.waits(3 * time.Hour)
		if len(r.desk.read) != 0 || slices.ContainsFunc(r.desk.asked, func(a []string) bool { return len(a) != 0 }) {
			t.Errorf("asked %q, read %q", r.desk.asked, r.desk.read)
		}
	})
}

func TestTheOnlyAccountIsAskedForWhereNoneIsChosen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.must(r.Engine.SetAccount(r.ctx, r.project, ""))
		r.asks(7)
		defer run(r.world, r.Leader)()
		settle()
		r.keeps("7 new")
		if !slices.Contains(r.desk.read, "olena 7") {
			t.Errorf("read as %q", r.desk.read)
		}
	})
}

func TestWhatAnotherAccountWasAskedIsReadNoMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.asks(7)
		defer run(r.world, r.Leader)()
		settle()
		r.must(r.Engine.SetAccount(r.ctx, r.project, "taras"))
		r.waits(time.Minute)
		r.desk.set(func(d *desk) { d.asked, d.read = nil, nil })
		r.waits(3 * time.Hour)
		r.keeps("7 new")
		if len(r.desk.asked) == 0 || len(r.desk.read) != 0 || slices.ContainsFunc(r.desk.asked, func(a []string) bool { return len(a) != 0 }) {
			t.Errorf("asked %q, read %q", r.desk.asked, r.desk.read)
		}
	})
}

func TestANameInTheChannelIsARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.desk.set(func(d *desk) {
			d.pulls[7] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}}
			d.pulls[8] = &forge.Reviews{Author: "olena", Opened: []time.Time{time.Now()}}
			d.pulls[9] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}, Ended: time.Now()}
		})
		// The forge is silent when the name is read: it is not lost.
		r.desk.down = fault{executors.Network}
		stop := run(r.world, r.Leader)
		settle()
		named := time.Now()
		r.names(pulls+"7/files", "https://github.com/other/name/pull/3", pulls+"8", pulls+"9", pulls+"99", "https://example.com/")
		r.waits(20 * time.Minute)
		r.keeps()
		r.desk.set(func(d *desk) { d.down = nil })
		settle()
		// Their own, one that is over, one that is none and those of other repositories ask nothing.
		r.keeps("7 new @")
		if got := r.shown(); len(got) != 1 {
			t.Errorf("shown %q", got)
		}
		var kept []external.KeptIncoming
		r.read(func(tx nodes.Tx) (err error) { kept, err = nodes.IncomingOf(tx); return err })
		if m := kept[0].Mention; !m.At.Equal(named.UTC()) || m.Link == "" || !kept[0].Since.Equal(m.At) {
			t.Errorf("%+v %+v", kept[0], m)
		}
		stop()

		// The message is past what is read of the channel, and the token is gone: the request stands by itself.
		r.keys.put("")
		r.waits(8 * 24 * time.Hour)
		defer run(r.world, r.again())()
		settle()
		r.keeps("7 new @")
		r.desk.set(func(d *desk) {
			p := *d.pulls[7]
			p.Reviews = []forge.Review{{Who: me, At: time.Now(), Verdict: forge.VerdictApproved, Commit: "a"}}
			d.pulls[7] = &p
		})
		settle()
		r.keeps("7 new @", "7 done @")
		// They are thanked, with their name.
		r.keys.put("xoxp-olena-00000")
		settle()
		r.names(pulls + "7")
		settle()
		r.keeps("7 new @", "7 done @")
		if got := r.shown(); len(got) != 1 {
			t.Errorf("shown %q", got)
		}
	})
}

func TestEachSourceIsReadWithoutTheOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.desk.set(func(d *desk) { d.pulls[8] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}} })
		defer run(r.world, r.Leader)()
		settle()
		// Slack is silent: what passes is said after a day, what lasts at once.
		r.room.set(func(c *room) { c.err = slackDown })
		r.asks(7)
		r.waits(20 * time.Hour)
		r.keeps("7 new")
		r.waits(8 * time.Hour)
		r.keeps("7 new", "no channel: Slack could not be reached")
		r.room.set(func(c *room) { c.err = notInChannel })
		settle()
		r.keeps("7 new", "no channel: Slack could not be reached", "no channel: you are not in this channel")
		r.room.set(func(c *room) { c.err = nil })
		// The forge is silent, and with it the branch the section stands on: the one fetched last is taken.
		r.bases.mu.Lock()
		r.bases.err = fault{executors.Network}
		r.bases.mu.Unlock()
		r.desk.set(func(d *desk) { d.down = fault{executors.Authentication} })
		r.names(pulls + "8")
		settle()
		r.keeps("7 new", "no channel: Slack could not be reached", "no channel: you are not in this channel", "no forge: authentication")
		r.desk.set(func(d *desk) { d.down = nil })
		settle()
		if got := r.kept(); got[len(got)-1] != "8 new @" {
			t.Errorf("kept %q", got)
		}
	})
}

// A channel that nobody reads any more is not silent: there is none, or the person took the token away.
func TestAChannelThatIsLeftIsNotSilent(t *testing.T) {
	for name, leave := range map[string]func(requested){
		"the team took it out":             func(r requested) { *r.section = external.DeclaredChannel{} },
		"the person took the token away":   func(r requested) { r.keys.put("") },
		"the forge does not answer either": nil,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRequested(t)
				silent := func() bool {
					var here nodes.Requests
					r.read(func(tx nodes.Tx) error {
						p, err := tx.Project(r.project)
						if err == nil {
							here, err = nodes.IncomingHere(tx, p)
						}
						return err
					})
					return !here.Channel.Unread.IsZero()
				}
				r.room.set(func(c *room) { c.err = notInChannel })
				defer run(r.world, r.Leader)()
				settle()
				if !silent() {
					t.Fatal("the channel is read")
				}
				if leave == nil {
					r.bases.mu.Lock()
					r.bases.err = noNetwork
					r.bases.mu.Unlock()
				} else {
					leave(r)
				}
				r.waits(time.Hour)
				if got := silent(); got != (leave == nil) {
					t.Errorf("silent %v", got)
				}
				r.keeps("no channel: you are not in this channel")
			})
		})
	}
}

// The time in which nobody read a channel, since there was none or no token, is no part of its silence.
func TestATimeInWhichNobodyReadTheChannelIsNoSilence(t *testing.T) {
	for name, change := range map[string]struct{ leave, back func(requested) }{
		"the team took it out":           {func(r requested) { r.section.ID = "" }, func(r requested) { r.section.ID = "C1" }},
		"the person took the token away": {func(r requested) { r.keys.put("") }, func(r requested) { r.keys.put("xoxp-olena-00000") }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRequested(t)
				r.room.set(func(c *room) { c.err = slackDown })
				defer run(r.world, r.Leader)()
				r.waits(time.Hour)
				change.leave(r)
				r.waits(30 * time.Hour)
				change.back(r)
				r.waits(20 * time.Hour)
				r.keeps()
				r.waits(8 * time.Hour)
				r.keeps("no channel: Slack could not be reached")
			})
		})
	}
}

// A name in the channel has the forge read at once, though the pull request was read minutes ago and did not change.
func TestANameHasAReadPullRequestReadAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.desk.set(func(d *desk) {
			d.pulls[7] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}, Reviews: []forge.Review{{Who: me, At: time.Now(), Verdict: forge.VerdictCommented}}}
		})
		defer run(r.world, r.Leader)()
		r.waits(time.Minute)
		read := func() (n int) { r.desk.set(func(d *desk) { n = len(d.read) }); return n }
		if n := read(); n != 1 {
			t.Fatalf("read %d times before the name", n)
		}
		r.keeps()
		r.names(pulls + "7")
		settle()
		if n := read(); n != 2 {
			t.Errorf("read %d times", n)
		}
		r.keeps("7 author @")
	})
}

func TestTheChannelTheProjectNamesIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		defer run(r.world, r.Leader)()
		settle()
		r.room.set(func(c *room) {
			if slices.Contains(c.reads, "C2") || !slices.Contains(c.reads, "C1") {
				t.Errorf("read %q", c.reads)
			}
			c.reads = nil
		})
		r.section.ID = "C2"
		settle()
		r.room.set(func(c *room) {
			if slices.Contains(c.reads, "C1") || !slices.Contains(c.reads, "C2") {
				t.Errorf("read %q", c.reads)
			}
			c.reads = nil
		})
		*r.section = external.DeclaredChannel{}
		calls := 0
		r.room.set(func(c *room) { calls = c.calls })
		r.waits(time.Hour)
		r.keys.put("")
		r.section.ID = "C1"
		r.waits(time.Hour)
		r.room.set(func(c *room) {
			if c.calls != calls {
				t.Errorf("Slack was asked %d times without a channel or a token", c.calls-calls)
			}
		})
		r.keeps()
	})
}

func TestAChannelThatIsNotReadToItsEndSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.desk.set(func(d *desk) {
			d.pulls[7] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}}
			d.pulls[8] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}}
		})
		r.names(pulls + "7")
		r.waits(time.Second)
		// The five pages hold a thousand.
		r.room.set(func(c *room) {
			for range 999 {
				c.land("U2", "", "a word")
				c.said[len(c.said)-1].At = c.said[len(c.said)-1].At.Add(time.Duration(len(c.said)) * time.Millisecond)
			}
		})
		r.waits(2 * time.Second)
		r.names(pulls + "8")
		r.waits(time.Second)
		defer run(r.world, r.Leader)()
		r.waits(time.Minute)
		got := r.kept()
		if len(got) != 2 || !strings.HasPrefix(got[0], "no channel: more than 1000 messages") || got[1] != "8 new @" {
			t.Errorf("kept %q", got)
		}
	})
}

func TestAPullRequestNobodyCanReadDoesNotVanish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.asks(7)
		r.asks(8)
		r.asks(9)
		// Nobody asked for this review, which is not known until it is read.
		r.desk.pulls[10] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}, Reviews: []forge.Review{{Who: me, At: time.Now(), Verdict: forge.VerdictCommented, Commit: "a"}}}
		r.desk.hidden[7], r.desk.hidden[10] = fault{executors.Validation}, fault{executors.Validation}
		r.desk.hidden[8] = fault{executors.Network}
		defer run(r.world, r.Leader)()
		r.waits(time.Minute)
		got := r.kept()
		slices.Sort(got)
		if !slices.Equal(got, []string{"10 ?validation", "7 ?validation", "9 new"}) {
			t.Fatalf("kept %q", got)
		}
		r.desk.set(func(d *desk) { d.hidden = nil })
		settle()
		if got := r.kept(); !slices.Contains(got, "8 new") || slices.Contains(got, "7 new") {
			t.Errorf("kept %q", got)
		}
		r.waits(time.Hour)
		if got := r.kept(); !slices.Contains(got, "7 new") || !slices.Contains(got, "10 done") || len(got) != 6 {
			t.Errorf("kept %q", got)
		}
	})
}

func TestAForgeWithoutReviewsAndAProjectThatGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.asks(7)
		r.desk.down = fault{executors.Configuration}
		defer run(r.world, r.Leader)()
		r.waits(2 * time.Hour)
		r.keeps("no forge: configuration")
		// The person disconnects the project while the forge answers.
		r.desk.set(func(d *desk) {
			d.down = nil
			d.during = func() {
				d.during = nil
				r.must(r.Engine.DisconnectProject(r.ctx, r.project))
			}
		})
		r.waits(time.Hour)
		r.keeps("no forge: configuration")
		if n := len(r.desk.asked); n > 30 {
			t.Errorf("a disconnected project was asked about %d times", n)
		}
	})
}

// To learn that a project names no channel, nothing is fetched: the branch says so as Reel or the person fetched it last.
func TestOnlyAProjectThatNamesAChannelIsFetchedForIt(t *testing.T) {
	for name, c := range map[string]struct {
		copied, clone, section string
		fetched                bool
	}{
		"there is no copy, and the clone names none":   {"", head, "C1", false},
		"neither names one":                            {head, head, "C1", false},
		"the clone names it, and there is no copy":     {"", base, "C1", true},
		"the clone alone names it":                     {head, base, "C1", true},
		"the copy alone names it":                      {base, head, "C1", true},
		"the section is there, and nobody can read it": {base, head, "broken", true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRequested(t)
				r.bases.fetched, r.section.ID = c.copied, c.section
				r.Leader.Base = func(context.Context, string) (string, error) { return c.clone, nil }
				r.asks(7)
				defer run(r.world, r.Leader)()
				r.waits(time.Hour)
				if n := r.bases.times(); n > 0 != c.fetched {
					t.Errorf("fetched %d times", n)
				}
				if n := len(r.room.reads); n > 0 != (c.fetched && c.section == "C1") {
					t.Errorf("the channel was read %d times", n)
				}
				// The forge is asked all the same.
				if got := r.kept(); !slices.Contains(got, "7 new") || slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "no channel") }) != (c.section == "broken") {
					t.Errorf("kept %q", got)
				}
			})
		})
	}
}

// What the channel alone told of stands in the records of one folder of the repository. Once that is disconnected,
// the other takes it over without telling of it twice.
func TestARequestOfTheChannelOutlivesItsFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		other := r.second(nodes.Off).ID
		r.must(r.Engine.SetAccount(r.ctx, other, "olena"))
		r.desk.pulls[7] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}}
		defer run(r.world, r.Leader)()
		settle()
		r.names(pulls + "7")
		settle()
		r.keeps("7 new @")
		folder, left := r.held()[0].Project, other
		if folder == other {
			left = r.project
		}
		r.must(r.Engine.DisconnectProject(r.ctx, folder))
		settle()
		r.keeps("7 new @", "7 new @")
		if got := r.held(); len(got) != 1 || got[0].Project != left || len(r.shown()) != 1 {
			t.Fatalf("taken over: %+v, shown %q", got, r.shown())
		}
		r.desk.set(func(d *desk) {
			p := *d.pulls[7]
			p.Reviews = []forge.Review{{Who: me, At: time.Now(), Verdict: forge.VerdictChanges, Commit: "a"}}
			p.Pushes = []forge.Push{{At: time.Now().Add(time.Minute), Before: "a", After: "b"}}
			d.pulls[7] = &p
		})
		settle()
		if got := r.shown(); len(got) != 2 || got[1] != "Back for your review: #7 Change 7, by ada" {
			t.Errorf("shown %q", got)
		}
	})
}

// One that ended while its folder was gone is over for the next folder of the same account, and is asked about no more.
func TestARequestThatEndedWithoutItsFolderIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRequested(t)
		r.desk.pulls[7] = &forge.Reviews{Author: "ada", Opened: []time.Time{time.Now()}}
		defer run(r.world, r.Leader)()
		settle()
		r.names(pulls + "7")
		settle()
		r.keeps("7 new @")
		r.must(r.Engine.DisconnectProject(r.ctx, r.project))
		// The message is read no more, so only the record tells of it.
		r.keys.put("")
		r.desk.set(func(d *desk) { p := *d.pulls[7]; p.Ended = time.Now(); d.pulls[7], d.asked, d.read = &p, nil, nil })
		other := r.second(nodes.Off).ID
		r.must(r.Engine.SetAccount(r.ctx, other, "taras"))
		named := func(a []string) bool { return len(a) != 0 }
		r.waits(2 * time.Hour)
		if r.keeps("7 new @"); len(r.desk.asked) == 0 || slices.ContainsFunc(r.desk.asked, named) || len(r.desk.read) != 0 {
			t.Errorf("as another account asked %q, read %q", r.desk.asked, r.desk.read)
		}
		r.must(r.Engine.SetAccount(r.ctx, other, "olena"))
		settle()
		r.keeps("7 new @", "7 done @")
		r.desk.set(func(d *desk) { d.asked = nil })
		r.waits(3 * time.Hour)
		if slices.ContainsFunc(r.desk.asked, named) || len(r.shown()) != 1 {
			t.Errorf("asked %q, shown %q", r.desk.asked, r.shown())
		}
	})
}
