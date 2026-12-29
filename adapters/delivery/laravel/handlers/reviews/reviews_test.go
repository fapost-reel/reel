package reviews_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

type item struct {
	URL, Title, Author, State, Unread string
	Number                            int
	Since                             *time.Time
	Named                             bool
}

type shown struct {
	Held     bool
	Requests struct {
		Read   bool
		Silent []struct {
			Source, Why string
			Read        bool
			Since       time.Time
		}
		Items []item
		Done  int
	}
	Pulls []struct {
		URL, Run, Task string
		Waits          []struct{ Name, Signal, Stuck string }
		Review         *struct {
			Read          bool
			Error, Unread string
			Rounds        int
		}
	}
	Board struct {
		Allowed bool
		Error   string
		Columns []string
		Cards   []struct {
			Issue, Column, Run, Task, Unread string
			Idle                             bool
			Ask                              *struct{ Why string }
		}
		Over int
		Sent *struct {
			URL    string
			Number int
		}
	}
}

func show(e *reeltest.Env, project string) (out shown) {
	e.Helper()
	page := e.Get("/projects/" + project + "/reviews")
	if page.Status != 200 {
		e.Fatalf("the page answers %d", page.Status)
	}
	page.Prop(e, "reviews", &out)
	return out
}

var github = external.IncomingSource{Kind: external.SourceForge, Name: "github.com/o/r olena"}

func TestTheRequestsStandByWhoseTurnItIsAndHowLong(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	second := e.AddProject("copy")
	if got := show(e, e.Project.ID).Requests; got.Read || len(got.Silent) != 0 || len(got.Items) != 0 {
		t.Fatalf("before the first look: %+v", got)
	}
	e.Must(e.Engine.IncomingRead(e.Ctx, e.Project.ID, github))
	e.Must(e.Engine.IncomingRead(e.Ctx, second.ID, github))
	if got := show(e, e.Project.ID).Requests; !got.Read || len(got.Items) != 0 {
		t.Fatalf("nobody asks: %+v", got)
	}
	now := time.Now().UTC().Truncate(time.Second)
	put := func(project string, number int, state external.State, ago time.Duration, more func(*external.Incoming)) {
		t.Helper()
		in := external.Incoming{Pull: fmt.Sprintf("https://github.com/o/r/pull/%d", number), Number: number, Title: "<b>Change</b>", Author: "ada", As: "olena", State: state}
		if ago > 0 {
			in.Since = now.Add(-ago)
		}
		if more != nil {
			more(&in)
		}
		e.Must(e.Engine.RecordIncoming(e.Ctx, project, in))
	}
	put(e.Project.ID, 1, external.New, 0, nil)
	put(e.Project.ID, 2, external.New, time.Hour, func(in *external.Incoming) { in.Mention = &external.Mention{At: now} })
	put(second.ID, 3, external.FollowUp, 5*time.Hour, nil)
	put(e.Project.ID, 4, external.Author, 2*time.Hour, nil)
	put(e.Project.ID, 5, "", 0, func(in *external.Incoming) { in.Unread = "github: the pushes are not shown" })
	for n := 100; n < 122; n++ {
		put(e.Project.ID, n, external.New, time.Hour, nil)
		put(e.Project.ID, n, external.Done, 0, nil)
	}
	e.Must(e.Engine.IncomingUnread(e.Ctx, e.Project.ID, external.IncomingSource{Kind: external.SourceForge, Why: "github: the token is not taken"}))
	for _, project := range []string{e.Project.ID, second.ID} {
		got := show(e, project).Requests
		var order []string
		for _, i := range got.Items {
			order = append(order, fmt.Sprintf("%d %s", i.Number, i.State))
		}
		if len(order) != 25 || got.Done != 22 {
			t.Fatalf("%d shown, %d over: %q", len(order), got.Done, order)
		}
		if want := []string{"3 follow_up", "4 author", "2 new"}; !slices.Equal(order[:3], want) {
			t.Errorf("the longest wait first: %q", order)
		}
		unknown := slices.IndexFunc(got.Items, func(i item) bool { return i.Number == 1 })
		if unknown < 3 || got.Items[unknown].Since != nil {
			t.Errorf("a wait of an unknown time: %q", order)
		}
		if at := slices.Index(order, "5 "); at < 0 || got.Items[at].Unread != "the pushes are not shown" {
			t.Errorf("a turn that is not known: %+v", got.Items)
		}
		if at := slices.Index(order, "121 done"); at < 0 || slices.Contains(order, "101 done") || slices.Index(order, "120 done") != at+1 {
			t.Errorf("the ones that are over: %q", order)
		}
		first, named := got.Items[0], got.Items[2]
		if first.URL != "https://github.com/o/r/pull/3" || first.Title != "<b>Change</b>" || first.Author != "ada" || first.Named || !first.Since.Equal(now.Add(-5*time.Hour)) || !named.Named {
			t.Errorf("%+v %+v", first, named)
		}
		if silent := got.Silent; !got.Read || project == e.Project.ID != (len(silent) == 1) || len(silent) == 1 && (silent[0].Source != "forge" || silent[0].Why != "the token is not taken" || silent[0].Since.IsZero()) {
			t.Errorf("the silence: %+v", got.Silent)
		}
		for _, one := range got.Silent {
			if !one.Read {
				t.Errorf("the forge was read before: %+v", one)
			}
		}
	}

	// Nobody looked as the account the person has chosen since, and a channel may fail at its first look.
	e.Must(e.Engine.SetAccount(e.Ctx, e.Project.ID, "petro"))
	e.Must(e.Engine.IncomingUnread(e.Ctx, e.Project.ID, external.IncomingSource{Kind: external.SourceChannel, Why: "nobody is there"}))
	got := show(e, e.Project.ID).Requests
	if got.Read || len(got.Items) != 0 || len(got.Silent) != 2 || got.Silent[0].Read || got.Silent[1].Read {
		t.Errorf("of an account nobody looked as: %+v", got)
	}
}

// world is a project whose runs were written as they are.
type world struct {
	*reeltest.Env
	like nodes.Run
}

func newWorld(t *testing.T) *world {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	return &world{e, e.Start("first")}
}

// run is a finished run of a task, which has a folder.
func (w *world) run(id, task, issue string) {
	w.Helper()
	if _, err := os.Stat(filepath.Join(w.Project.Path, ".ai", "workspace", "tasks", task)); err != nil {
		w.Must(w.Engine.CreateTask(w.Ctx, w.Project.ID, nodes.NewTask{ID: task, Title: "A change", Goal: "It changes.", Class: process.T1}))
	}
	r := w.like
	r.ID, r.Task, r.Issue, r.Tree, r.Status = id, task, issue, "/work/trees/"+id, nodes.RunCompleted
	r.Route.External = []external.Stage{{Name: "team-review", Signal: external.Approved}, {Name: "qa", Signal: external.Person}}
	w.Must(w.Store.Write(w.Ctx, func(tx nodes.Tx) error {
		of, err := tx.Task(w.like.Project, w.like.Task)
		if err != nil {
			return err
		}
		if _, err := tx.Task(w.like.Project, task); err != nil {
			of.ID = task
			if err := tx.InsertTask(of); err != nil {
				return err
			}
		}
		return tx.InsertRun(r)
	}))
}

func (w *world) say(run, kind, reason string) {
	w.Helper()
	w.Must(w.Store.Write(w.Ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		now := w.Engine.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
			Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now})
	}))
}

func TestOnlyThePullRequestsThatAreOpenStandWithTheirRounds(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := time.Now().UTC().Add(-time.Hour)
	ada := forge.Reviewer{Name: "ada", Kind: forge.ReviewerPerson}
	read := forge.Reviews{Author: "olena", Opened: []time.Time{at}, Requests: []forge.Request{{Who: ada, At: at}},
		Reviews: []forge.Review{{Who: ada, At: at.Add(time.Minute), Verdict: forge.VerdictChanges, Commit: "A"}}}
	address := func(n int) string { return fmt.Sprintf("https://github.com/o/r/pull/%d", n) }
	for n, id := range []string{"sent", "again", "merged", "closed", "over", "broken", "silent"} {
		task := map[string]string{"again": "sent"}[id]
		if task == "" {
			task = id
		}
		w.run(id, task, "")
		if id == "again" {
			n = 0
		}
		w.say(id, nodes.PullOpened, address(n))
		w.say(id, external.Waiting, "team-review")
	}
	w.say("merged", nodes.PullMerged, "")
	w.say("closed", nodes.PullUnwatched, "it was closed")
	w.Must(w.Engine.RecordReviews(w.Ctx, "again", read))
	ended := read
	ended.Ended = at.Add(2 * time.Minute)
	w.Must(w.Engine.RecordReviews(w.Ctx, "over", ended))
	w.say("broken", nodes.PullReviews, strings.Repeat("0", 64))
	w.Must(w.Engine.ReviewsUnread(w.Ctx, "silent", "github: olena may not read it", true))

	got := show(w.Env, w.Project.ID).Pulls
	var runs []string
	for _, p := range got {
		runs = append(runs, p.Run)
	}
	if !slices.Equal(runs, []string{"silent", "broken", "again"}) {
		t.Fatalf("%q", runs)
	}
	silent, broken, again := got[0], got[1], got[2]
	if silent.Review.Unread != "olena may not read it" || silent.Review.Read || silent.Waits[0].Stuck != "unread" {
		t.Errorf("not read: %+v", silent)
	}
	if broken.Review.Error == "" {
		t.Errorf("what cannot be opened: %+v", broken)
	}
	if again.Task != "sent" || again.URL != address(0) || again.Review.Rounds != 1 || len(again.Waits) != 1 || again.Waits[0].Name != "team-review" || again.Waits[0].Signal != "approved" {
		t.Errorf("%+v", again)
	}
	if other := show(w.Env, w.AddProject("other").ID).Pulls; len(other) != 0 {
		t.Errorf("of another project: %+v", other)
	}
}

func TestEveryCardStandsInItsColumnOrIsCounted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if got := show(w.Env, w.Project.ID).Board; got.Allowed || got.Error != "" || got.Cards == nil {
		t.Fatalf("no board: %+v", got)
	}
	w.run("idle", "FP-1-idle", "FP-1")
	w.run("done", "FP-2-done", "FP-2")
	w.say("done", nodes.PullOpened, "https://github.com/o/r/pull/2")
	w.say("done", nodes.PullMerged, "")
	w.Must(w.Engine.AllowBoard(w.Ctx, w.Project.ID, external.Setup{Digest: "d1", Columns: []string{"Open", "In Review", "Done"},
		Moves: external.BoardMoves{Started: "Open", Opened: "In Review"}}))
	card := func(run, kind string, record external.CardRecord) {
		t.Helper()
		record.Issue = strings.ToUpper(run)
		reason, err := record.Reason()
		w.Must(err)
		w.say(run, kind, reason)
	}
	for _, n := range []int{3, 4, 5, 6} {
		id := fmt.Sprintf("fp-%d", n)
		w.run(id, fmt.Sprintf("FP-%d-a", n), fmt.Sprintf("FP-%d", n))
		w.say(id, nodes.PullOpened, fmt.Sprintf("https://github.com/o/r/pull/%d", n))
	}
	card("fp-4", external.CardFound, external.CardRecord{Column: "In Review"})
	card("fp-5", external.CardFound, external.CardRecord{Column: "Open"})
	card("fp-5", external.CardAsks, external.CardRecord{Column: "<b>Odd</b>", To: "In Review", For: 7, Why: external.AskUnknown})
	card("fp-6", external.CardUnread, external.CardRecord{Why: "the server's program is not found"})

	got := show(w.Env, w.Project.ID).Board
	if !got.Allowed || got.Error != "" || !slices.Equal(got.Columns, []string{"Open", "In Review", "Done"}) || got.Over != 1 || len(got.Cards) != 5 {
		t.Fatalf("%+v", got)
	}
	idle, unread, found, asks, silent := got.Cards[0], got.Cards[1], got.Cards[2], got.Cards[3], got.Cards[4]
	if idle.Issue != "FP-1" || !idle.Idle || idle.Column != "" || idle.Run != "idle" || idle.Task != "FP-1-idle" {
		t.Errorf("nothing leads it: %+v", idle)
	}
	if unread.Issue != "FP-3" || unread.Idle || unread.Column != "" {
		t.Errorf("not read yet: %+v", unread)
	}
	if found.Column != "In Review" || found.Idle || found.Ask != nil {
		t.Errorf("found: %+v", found)
	}
	// While it is asked about it is where it was read then, as on the page of its run.
	if asks.Column != "<b>Odd</b>" || asks.Ask == nil {
		t.Errorf("asked about: %+v", asks)
	}
	if silent.Unread == "" {
		t.Errorf("not read any more: %+v", silent)
	}

	// Without its folder every task would look closed, and every card finished.
	w.Must(os.Rename(w.Project.Path, w.Project.Path+"-moved"))
	if got := show(w.Env, w.Project.ID).Board; !strings.Contains(got.Error, "is not there") || len(got.Cards) != 0 || got.Over != 0 {
		t.Errorf("without the folder: %+v", got)
	}
}

// A board that was allowed with its sending is on no branch yet, and the page says where it is until it is there.
func TestTheSectionOnItsWayIsNamed(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	if got := show(e, e.Project.ID).Board; got.Sent != nil {
		t.Fatalf("nothing was sent: %+v", got.Sent)
	}
	change := nodes.FileChange{
		ID: "one", Kind: nodes.BoardText, Project: e.Project.ID, Branch: "task/board-1", Base: "abc", BaseBranch: "main", Level: reach.Merge,
		Keys: []string{"https://team.youtrack.cloud", "Open", "Done"}, Text: "x", Commit: "sha", At: time.Unix(1_800_000_000, 0), State: nodes.ChangeSending,
	}
	e.Must(e.Engine.RecordFileChange(e.Ctx, change, nodes.Anew{}))
	if got := show(e, e.Project.ID).Board; got.Sent != nil {
		t.Fatalf("no board is allowed: %+v", got.Sent)
	}
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1", Columns: []string{"Open", "Done"}, Moves: external.BoardMoves{Merged: "Done"}}))
	if got := show(e, e.Project.ID).Board; got.Sent == nil || got.Sent.URL != "" || got.Sent.Number != 0 {
		t.Fatalf("before its pull request: %+v", got.Sent)
	}
	change.State, change.PullURL, change.PullNumber = nodes.ChangeOpened, "https://github.com/o/r/pull/7", 7
	e.Must(e.Engine.MoveFileChange(e.Ctx, change))
	if got := show(e, e.Project.ID).Board; got.Sent == nil || got.Sent.URL != change.PullURL || got.Sent.Number != 7 {
		t.Errorf("left open for a person: %+v", got.Sent)
	}
	second := change
	second.ID, second.State, second.PullURL, second.PullNumber = "two", nodes.ChangeSending, "", 0
	e.Must(e.Engine.RecordFileChange(e.Ctx, second, nodes.Anew{}))
	second.State, second.Reason = nodes.ChangeFailed, "the push was refused"
	e.Must(e.Engine.MoveFileChange(e.Ctx, second))
	if got := show(e, e.Project.ID).Board; got.Sent != nil {
		t.Errorf("it comes to no branch any more: %+v", got.Sent)
	}
}

func TestWhatIsNotReadWhileGitIsHeldIsSaid(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	if show(e, e.Project.ID).Held {
		t.Error("held from the start")
	}
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(e.Project.ID)
		if err != nil {
			return err
		}
		p.Tampered = ".git/config"
		return tx.UpdateProject(p)
	}))
	if !show(e, e.Project.ID).Held {
		t.Error("git is held, and the page does not say so")
	}
	if status := e.Get("/projects/none/reviews").Status; status != 404 {
		t.Errorf("no such project: %d", status)
	}
}
