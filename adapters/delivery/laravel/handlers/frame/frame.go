// Package frame is what stands around every page of a project: the projects to switch between,
// the autopilot, the runs and what was decided without the person. Its props are the page's own,
// never the domain's records.
package frame

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Autopilot struct {
	Position string `json:"position"`
	// Suspended is why the autopilot takes no new task, or "".
	Suspended string `json:"suspended"`
	// Again is when Reel tries by itself: after a suspension, or the wait that Waits names.
	Again *time.Time `json:"again"`
	// Waits is why its running runs wait: "", "provider_limit" or "network".
	Waits string `json:"waits"`
	// Reach is the project's level: how far Reel takes the work of its runs.
	Reach string `json:"reach"`
}

type Run struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Class string `json:"class"`
	Mode  string `json:"mode"`
	Fix   bool   `json:"fix"`
	// InCheckout says that the run works in the project's folder and holds it while it is not finished.
	InCheckout bool      `json:"inCheckout"`
	Status     string    `json:"status"`
	Need       string    `json:"need"`
	Reason     string    `json:"reason"`
	Evaluation string    `json:"evaluation"`
	Acceptance string    `json:"acceptance"`
	CreatedAt  time.Time `json:"createdAt"`
	// Strip says of each stage of the route how far it is: "", "running", "done", "waiting",
	// "failed" or "cancelled".
	Strip []string `json:"strip"`
	// AsksMerge says that a person is asked whether to merge what the finished run sent.
	AsksMerge bool `json:"asksMerge"`
	// PullLeft is its pull request that Reel stopped leading, null when there is none.
	PullLeft *acts.Left `json:"pullLeft"`
	// Script is the word for the scripts of the run's merge: "failed", "unknown", "waits" or "".
	Script string `json:"script"`
	// CardAsks says that a question about the card of the run's issue waits for the person.
	CardAsks bool `json:"cardAsks"`
	// MessageAsks says so of a message to the team about its pull request.
	MessageAsks bool `json:"messageAsks"`
	// Finished is the server's word that nothing of the run goes on or waits for anybody.
	Finished bool `json:"finished"`
	// Proposed says that an agent proposes something about it that waits for a press.
	Proposed bool `json:"proposed"`
}

// Notice is the newest Telegram message when it did not certainly go out.
type Notice struct {
	// State is "failed" or "unknown", Where the project and the task.
	State  string    `json:"state"`
	Reason string    `json:"reason"`
	Where  string    `json:"where"`
	At     time.Time `json:"at"`
}

// LastNotice is the warning that stands over every page, nil when the newest message that ended got
// through or no chat is chosen.
func LastNotice(tx nodes.Tx) (*Notice, error) {
	m, err := tx.Machine()
	if err != nil || m.Chat == "" {
		return nil, err
	}
	return Undelivered(tx, nodes.ChannelTelegram)
}

// Undelivered is the newest message of a channel that ended, when it did not certainly go out.
func Undelivered(tx nodes.Tx, channel nodes.Channel) (*Notice, error) {
	list, err := tx.Notices(nodes.NoticeFilter{Channel: channel, Newest: true, Limit: 1,
		States: []nodes.NoticeState{nodes.NoticeSent, nodes.NoticeFailed, nodes.NoticeUnknown}})
	if err != nil || len(list) == 0 || list[0].State == nodes.NoticeSent {
		return nil, err
	}
	n := list[0]
	p, err := tx.Project(n.Project)
	// It tells of a project that was disconnected since: there is nothing to look at.
	if errors.Is(err, nodes.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	where := filepath.Base(p.Path)
	if n.Task != "" {
		where += " · " + n.Task
	}
	return &Notice{State: string(n.State), Reason: n.Note, At: n.Updated, Where: where}, nil
}

type Frame struct {
	Projects  []Project
	Project   Project
	Autopilot Autopilot
	// Runs are one for each task, its last, and those before it that are not finished; newest
	// first. Newest is the id of the newest run of all, or "".
	Runs   []Run
	Newest string
	// Waiting is how many things wait for the person's press on each page of the project.
	Waiting map[acts.Place]int
	// Notice is nil when there is nothing to warn of.
	Notice *Notice
	// Now is when this was read, by the server's clock.
	Now time.Time
}

// Props are the props every page of a project has.
func (f Frame) Props() inertia.Props {
	return inertia.Props{
		"projects": f.Projects, "project": f.Project, "autopilot": f.Autopilot, "runs": f.Runs,
		"waitingCount": f.Waiting, "notice": f.Notice, "now": f.Now,
	}
}

func NewProject(p nodes.Project) Project {
	return Project{ID: p.ID, Name: filepath.Base(p.Path), Path: p.Path}
}

func Projects(tx nodes.Tx) ([]Project, error) {
	all, err := tx.Projects()
	if err != nil {
		return nil, err
	}
	out := make([]Project, len(all))
	for i, p := range all {
		out[i] = NewProject(p)
	}
	return out, nil
}

// tries fills in when Reel goes on by itself: with a suspension, or else with the runs that wait for
// the provider, the first of them to go on.
func (a *Autopilot) tries(tx nodes.Tx, p nodes.Project) error {
	at, ok, err := nodes.NextTry(tx, p)
	if err != nil || p.Suspended != "" {
		if ok {
			a.Again = &at
		}
		return err
	}
	runs, err := tx.Runs(nodes.RunFilter{Project: p.ID, Status: nodes.RunRunning})
	if err != nil {
		return err
	}
	for _, r := range runs {
		until, why, err := nodes.PostponedOf(tx, r)
		if err != nil {
			return err
		}
		if !until.IsZero() && (a.Again == nil || until.Before(*a.Again)) {
			a.Again, a.Waits = &until, string(why)
		}
	}
	return nil
}

// Load reads the frame of a project, inside the transaction of the page it stands around.
func Load(tx nodes.Tx, project string, now time.Time) (Frame, error) {
	f := Frame{Runs: []Run{}, Now: now}
	p, err := tx.Project(project)
	if err != nil {
		return f, err
	}
	f.Project = NewProject(p)
	f.Autopilot = Autopilot{Position: string(p.Autopilot), Suspended: p.Suspended, Reach: string(p.Reach)}
	if err = f.Autopilot.tries(tx, p); err != nil {
		return f, err
	}
	if f.Projects, err = Projects(tx); err != nil {
		return f, err
	}
	if f.Notice, err = LastNotice(tx); err != nil {
		return f, err
	}
	all, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return f, err
	}
	if len(all) > 0 {
		f.Newest = all[len(all)-1].ID
	}
	if f.Runs, err = rows(tx, p, all, true); err != nil {
		return f, err
	}
	waits, err := acts.ForPerson(tx, project)
	if err != nil {
		return f, err
	}
	f.Waiting = map[acts.Place]int{}
	for _, place := range []acts.Place{acts.OnRun, acts.OnQueue, acts.OnSpecs} {
		f.Waiting[place] = waits.At(place)
	}
	for i := range f.Runs {
		f.Runs[i].Proposed = waits.Asks(f.Runs[i].ID)
	}
	return f, nil
}

// Unfinished are the rows of the project's list of runs that stand over its finished ones.
func Unfinished(tx nodes.Tx, project string) ([]Run, error) {
	p, err := tx.Project(project)
	if err != nil {
		return nil, err
	}
	all, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return nil, err
	}
	return rows(tx, p, all, false)
}

// rows are the list of all a project's runs, the newest first, with those that are finished or without.
func rows(tx nodes.Tx, p nodes.Project, all []nodes.Run, finished bool) ([]Run, error) {
	out := []Run{}
	cards, err := nodes.AskedCards(tx, p)
	if err != nil {
		return nil, err
	}
	messages, err := nodes.AskedMessages(tx, p.ID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range slices.Backward(all) {
		// The run that only judged the class would show its task twice; the run that followed
		// links to it.
		if r.Status == nodes.RunSuperseded && r.Class == "" {
			continue
		}
		// An earlier run of a task keeps a row of its own only while something of it goes on:
		// the newer one must not hide what waits for a person.
		earlier := seen[r.Task]
		seen[r.Task] = true
		carded := slices.ContainsFunc(cards, func(c nodes.AskedCard) bool { return c.Run.ID == r.ID })
		told := slices.ContainsFunc(messages, func(m nodes.AskedMessage) bool { return m.Run.ID == r.ID })
		if earlier && calledOff(r.Status) && !carded && !told {
			continue
		}
		s, err := standingOf(tx, r)
		if err != nil {
			return nil, err
		}
		s.card, s.message, s.finished = carded, told, s.finished && !carded && !told
		if s.finished && (earlier || !finished) {
			continue
		}
		run, err := newRun(tx, r, s)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

func NewRun(tx nodes.Tx, r nodes.Run) (Run, error) {
	s, err := standingOf(tx, r)
	if err != nil {
		return Run{}, err
	}
	return newRun(tx, r, s)
}

func newRun(tx nodes.Tx, r nodes.Run, s standing) (Run, error) {
	out := Run{
		ID: r.ID, Task: r.Task, Class: string(r.Class), Mode: string(r.Mode), Fix: r.Fix, InCheckout: r.InCheckout(), Status: string(r.Status),
		Need: string(r.Need), Reason: r.Reason, Evaluation: string(r.Evaluation()), CreatedAt: r.CreatedAt,
		AsksMerge: s.asks, PullLeft: s.left, Script: s.script, CardAsks: s.card, MessageAsks: s.message, Finished: s.finished,
	}
	acceptance, err := tx.Acceptance(r.ID)
	if err != nil {
		return out, err
	}
	out.Acceptance = string(acceptance)
	made, err := tx.Nodes(r.ID)
	if err != nil {
		return out, err
	}
	taken, err := Taken(tx, r, made)
	if err != nil {
		return out, err
	}
	out.Strip = strip(r, made, taken)
	return out, nil
}

// standing is what a run has going on once its stages are over.
type standing struct {
	asks     bool
	left     *acts.Left
	script   string
	card     bool
	message  bool
	finished bool
}

// calledOff reports whether a run ended with nothing sent, so that nothing more comes of it.
func calledOff(s nodes.RunStatus) bool {
	return s == nodes.RunCancelled || s == nodes.RunFailed || s == nodes.RunSuperseded
}

// standingOf reads whether anything of a run goes on or waits. A completed status does not say it:
// the merge, the stages outside and the project's scripts all come after it.
func standingOf(tx nodes.Tx, r nodes.Run) (s standing, err error) {
	if r.Status != nodes.RunCompleted {
		s.finished = calledOff(r.Status)
		return s, nil
	}
	pull, err := nodes.PullOf(tx, r.ID)
	if err != nil {
		return s, err
	}
	s.asks = acts.MergeAsked(r, pull)
	if s.left, err = acts.ReadLeft(tx, r, pull); err != nil {
		return s, err
	}
	var scripts []nodes.Scripts
	busy := false
	for _, moment := range nodes.ScriptMoments {
		one, err := nodes.ScriptsOf(tx, r.ID, moment)
		if err != nil {
			return s, err
		}
		scripts = append(scripts, one)
		// Due or running asks for nothing, and may yet come to ask.
		busy = busy || slices.ContainsFunc(one.List, func(s nodes.Script) bool {
			return s.State == nodes.ScriptDue || s.State == nodes.ScriptRunning
		})
	}
	s.script = nodes.ScriptMark(scripts...)
	outside, err := nodes.WaitsOf(tx, r)
	if err != nil {
		return s, err
	}
	s.finished = !s.asks && s.script == "" && !busy && !pull.Open() && !slices.ContainsFunc(outside, external.Wait.Open)
	return s, nil
}

// strip reads each stage off its newest node. The node a waiting run is at is the one waited on,
// though it may have finished with its question.
func strip(r nodes.Run, made []nodes.Node, taken map[string]bool) []string {
	out := make([]string, len(r.Route.Stages))
	for i, stage := range r.Route.Stages {
		if taken[stage.Name] {
			out[i] = "done"
		}
		for j, n := range made {
			// The reader of a repair has no segment of its own: that of the last review shows it.
			if _, at := r.Route.Stage(n.Stage); at != i {
				continue
			}
			switch {
			// A paused run asks for nothing, so no segment of its strip does.
			case r.Status == nodes.RunWaiting && r.Need != nodes.NeedPaused && j == len(made)-1:
				out[i] = "waiting"
			case n.Status == nodes.NodeCompleted:
				out[i] = "done"
			case n.Status == nodes.NodeFailed:
				out[i] = "failed"
			case n.Status == nodes.NodeCancelled:
				out[i] = "cancelled"
			case r.Need == nodes.NeedPaused:
				out[i] = ""
			case n.Status == nodes.NodeRunning, n.Status == nodes.NodeWaiting:
				out[i] = "running"
			default:
				out[i] = ""
			}
		}
	}
	return out
}

// Taken are the stages of a route, by name, that a run took as done from the run it replaced: those
// before its first node and, where it continues that run on a newer commit, all it passed over on the
// way to where it went on.
func Taken(tx nodes.Tx, r nodes.Run, made []nodes.Node) (map[string]bool, error) {
	out := map[string]bool{}
	if r.Previous == "" || len(made) == 0 {
		return out, nil
	}
	on, err := nodes.ContinuedOnFresh(tx, r.Previous)
	if err != nil {
		return nil, err
	}
	_, last := r.Route.Stage(made[0].Stage)
	own := map[string]bool{}
	for _, n := range made {
		own[n.Stage] = true
		if _, at := r.Route.Stage(n.Stage); on {
			last = max(last, at)
		}
	}
	for i, s := range r.Route.Stages {
		// The reader of a repair stands at the last review, which it did not make.
		if i <= last && !own[s.Name] {
			out[s.Name] = true
		}
	}
	return out, nil
}

// Fail answers for an error of the store: what is not there is a page that is not there.
func Fail(err error) *web.Response {
	if errors.Is(err, nodes.ErrNotFound) {
		return web.Abort(404)
	}
	return web.Fail(err)
}

// messageShown is how much of a message is kept, in bytes. The errors are flashed into a cookie of
// 4096 bytes: with one that does not fit, such as a list of changed files, all of them would be lost.
const messageShown = 900

// Short cuts a message to what reaches the page as a refusal.
func Short(message string) string {
	if len(message) <= messageShown {
		return message
	}
	// Never in the middle of a character.
	return strings.ToValidUTF8(message[:messageShown], "") + "…"
}

// Said is an error as the page shows it: a sentence, without the kind the domain marks it with, cut
// to what a refusal may take.
func Said(err error) string {
	text := strings.ReplaceAll(err.Error(), nodes.ErrRefused.Error()+": ", "")
	first, size := utf8.DecodeRuneInString(text)
	text = string(unicode.ToUpper(first)) + text[size:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return Short(text)
}

// wordsWithin bounds the asking of a forge for its words: it may start git, ssh or glab.
const wordsWithin = 2 * time.Second

// Words are those ask gives for the checkout's origin, waited for no longer than wordsWithin.
func Words(ctx context.Context, ask func(context.Context, string) forge.Words, root string) forge.Words {
	ctx, cancel := context.WithTimeout(ctx, wordsWithin)
	defer cancel()
	return ask(ctx, root)
}
