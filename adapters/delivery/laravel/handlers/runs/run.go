package runs

import (
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Run is one run with its route.
type Run struct {
	frame.Run
	// Runs are every run of the task, this one among them, the newest first.
	Runs []frame.TaskRun `json:"runs"`
	// Depth is "" for the full route.
	Depth string `json:"depth"`
	// Judged says what class the run of a task with none was given first, and by whom; null for a
	// task that came with its class, and while the agent's word waits to be agreed.
	Judged *Judged `json:"judged"`
	// Criteria are what the work is verified against, as far as the documents state them.
	Criteria Criteria `json:"criteria"`
	// Next is the run that replaced this one, Previous the run with no class that this one
	// followed; "" when there is none.
	Next     string `json:"next"`
	Previous string `json:"previous"`
	// Continues is the run whose work this one continues on a newer commit, "" when there is none.
	Continues string `json:"continues"`
	// Resolves is the run whose pull request this one resolves a conflict of, ResolvedBy the newest run
	// that was started to resolve a conflict of this one's, "" when there is none.
	Resolves   string `json:"resolves"`
	ResolvedBy string `json:"resolved_by"`
	// Lowered says from what class the work came down, null when it did not.
	Lowered    *Lowered `json:"lowered"`
	BaseCommit string   `json:"baseCommit"`
	// ReadAt is when these figures were read: what still runs or waits counts on from it.
	ReadAt time.Time `json:"readAt"`
	// Stages are all of the route, those not started included.
	Stages []Stage `json:"stages"`
	// Outside are the stages that people carry out outside Reel once the run sent its pull request.
	Outside []Outside `json:"outside"`
	// Review is that of its pull request; null for a run that opened none.
	Review *Review `json:"review"`
	// Card is that of its issue on the team's board; null where there is none to follow.
	Card *Card `json:"card"`
	// Channel is what was said to the team about it; null while nothing was asked.
	Channel *Channel `json:"channel"`
	// Findings are what review found, what blocks first.
	Findings []Finding `json:"findings"`
	// Defects is what a person said the run broke after its merge; null while it is not merged.
	Defects *acts.Defects `json:"defects"`
	// Approved is the yes to the design, null while there is none.
	Approved *Approved `json:"approved"`
	Sums     []Sum     `json:"sums"`
	Times    Times     `json:"times"`
	// Cancelling says that a cancel is recorded and an attempt is still being stopped for it.
	Cancelling bool `json:"cancelling"`
	// History is every decision about the run and those it replaced, the oldest first.
	History []Intervention `json:"history"`
	// working says that an attempt of the run has not ended.
	working bool
	// Pause is the pause that stands, null when none was asked.
	Pause *Pause `json:"pause"`
	// Stoppable is the attempt a stop can name, null when none works.
	Stoppable *Stoppable `json:"stoppable"`
	// Stopped is who stopped the stage the run waits at, null at any other stop.
	Stopped *Said `json:"stopped"`
	// Held says that a person asked not to merge and the wait has not ended yet.
	Held bool `json:"held"`
	// Left says what a manual run left in the main checkout, and why; "" when nothing.
	Left string `json:"left"`
	// Reach is the level the run was started under.
	Reach string `json:"reach"`
	// MergeSince is what the wait for a merge counts from: the end of the ship stage, or the
	// person's last yes or "Check again"; null before there is either.
	MergeSince *time.Time `json:"mergeSince"`
	// Allowed says that the person said yes to the merge.
	Allowed bool `json:"allowed"`
	// OneYes says that the yes to sending was to the merge too: it is not asked for again.
	OneYes bool `json:"oneYes"`
	// Asked is what the person is asked about merging; null while they are not.
	Asked *Asked `json:"asked"`
	// Own is what is known of the checks Reel ran itself, null when it ran them all or nothing is sent.
	Own *OwnChecks `json:"own"`
	// Unchecked is what did not run here of a run without stops that was merged, or is about to be.
	Unchecked []string `json:"unchecked"`
	// Merge says how the wait for a merge ended; null while it has not.
	Merge *Merge `json:"merge"`
	// Scripts are the project's scripts of the run's merge; null when there are none.
	Scripts *mergeScripts `json:"scripts"`
}

// OwnChecks is what is known of the checks Reel ran itself for a run that they do not all cover.
type OwnChecks struct {
	Known bool `json:"known"`
	Ran   bool `json:"ran"`
	// Without are the profiles that Reel does not run.
	Without []string `json:"without"`
}

// Intervention is one time a person, the autopilot or Reel decided about a run.
type Intervention struct {
	At       time.Time `json:"at"`
	By       string    `json:"by"`
	Stage    string    `json:"stage"`
	Kind     string    `json:"kind"`
	Question string    `json:"question"`
	Choice   string    `json:"choice"`
	// Reason is "" when none was named, For the digest or commit a yes was for.
	Reason string `json:"reason"`
	For    string `json:"for"`
	// Cause is why a run was sent back, one of nodes.BackCause.
	Cause string `json:"cause,omitempty"`
	// Client is the program of an agent's conversation.
	Client string `json:"client,omitempty"`
}

// Said is a person's word on a run, an agent's or Reel's own.
type Said struct {
	// By is "you", "agent" or "reel", and Client the program of an agent's conversation.
	By     string    `json:"by"`
	Client string    `json:"client,omitempty"`
	At     time.Time `json:"at"`
	Why    string    `json:"why"`
}

// Pause is a request to begin nothing more. Honoured says that the run waits for it now.
type Pause struct {
	Said
	Honoured bool `json:"honoured"`
	// Since is when the run began to wait for it, null before.
	Since *time.Time `json:"since"`
}

type Stoppable = acts.Stoppable

// Proven is a criterion and the check of the pull request that proves it.
type Proven struct {
	What  string `json:"what"`
	Check string `json:"check"`
}

// Asked is the pull request a person is asked whether to merge, at the commit they are asked about.
type Asked struct {
	Commit string `json:"commit"`
	// Number and URL are "" and 0 when what was sent cannot be read.
	Number int    `json:"number"`
	URL    string `json:"url"`
	// Version is not known either then.
	Version Version `json:"version"`
	// Left are the names of what its verification left to CI, none when everything ran here.
	Left []string `json:"left"`
	// MacOnly names, by package, the tests built for macOS alone that did not run here.
	MacOnly []string `json:"macOnly"`
	// Proven are the criteria that only a check of the pull request proves.
	Proven []Proven `json:"proven"`
	// Unproven are the criteria that could not be proven here, each with what could not run.
	Unproven []nodes.OpenRow `json:"unproven"`
	// Updated says that the commit is not the one that was sent: Reel brought the branch up to date.
	// held is that the new one raises the version or may.
	Updated bool `json:"updated"`
	held    bool
	// Conflict says that the run resolved a conflict with the default branch, and Kept what its last
	// report says was kept of each file, empty when that cannot be read. change is that report's digest.
	Conflict bool     `json:"conflict"`
	Kept     []string `json:"kept"`
	change   string
}

// Version is what a sent commit does to the version the project declares. File, Old and New are set
// for a raise; Known is false when it cannot be told whether there is one.
type Version struct {
	Known bool   `json:"known"`
	File  string `json:"file"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// Merge is how a run that was to be merged ended. Merged is not accepted: that stays the person's.
type Merge struct {
	Merged bool `json:"merged"`
	// Reason says why it was not.
	Reason string `json:"reason"`
	// Left names the end of the wait that left it open, for "Check again"; 0 when it was merged.
	Left int64 `json:"left"`
	// Next says that the run that resolved its conflict leads the pull request since.
	Next bool `json:"next"`
	// Task is what became of the task of a merged run: "waits" to be closed, "open" for good, "" when
	// there is nothing to say; Why is why it is open.
	Task string `json:"task"`
	Why  string `json:"why"`
}

// Judged is the first class of a task that had none.
type Judged struct {
	Class  string `json:"class"`
	Reason string `json:"reason"`
	// By is "agent", "person" when a person chose another than the agent did, or "file" when it was
	// written into the task's state.
	By string `json:"by"`
}

// Criteria are those of the specification, and of the brief while there is none.
type Criteria struct {
	Items []string `json:"items"`
	// Source is "specification", "brief" or "" when neither states any.
	Source string `json:"source"`
	// Error says why they cannot be shown.
	Error string `json:"error"`
}

// Lowered is the highest class of the runs before, and why the work was taken for less.
type Lowered struct {
	From   string `json:"from"`
	Reason string `json:"reason"`
}

type Stage struct {
	// Before says that the run before made what the stage makes, so this run does not.
	Before bool     `json:"before"`
	Name   string   `json:"name"`
	Reads  []string `json:"reads"`
	Writes string   `json:"writes"`
	// Executor is what the stage runs on: that of its newest node that began, else, while the run goes
	// on, what it would begin on now, and in a finished one what the route names.
	Executor Executor `json:"executor"`
	// Nodes are every node made for the stage: repeats and those after an answer too.
	Nodes []NodeBrief `json:"nodes"`
}

type NodeBrief struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// From is the node this one grew out of.
	From string `json:"from"`
	// Wrote is the kind of the artifact the node ended with: its output, or questions.
	Wrote string `json:"wrote"`
	// Given are the artifacts that came to the run with this node and that no stage of it wrote:
	// the brief, a person's answers, what Reel itself wrote down. Their texts come with the node.
	Given []Given `json:"given"`
	// Attempts are the node's, each with what it used and when it ran; Waits are the times the
	// run waited for a person at this node.
	Attempts    []RouteAttempt `json:"attempts"`
	Waits       []Span         `json:"waits"`
	Sums        []Sum          `json:"sums"`
	MaxAttempts int            `json:"maxAttempts"`
	// Carried says that no agent worked here: the change was taken as it was from the run before.
	Carried bool `json:"carried"`
}

// Given is an artifact a node was the first to receive.
type Given struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type RouteAttempt struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Status string `json:"status"`
	// Kind is why the attempt failed, or "".
	Kind string `json:"kind"`
	Sums []Sum  `json:"sums"`
	// Span is null for an attempt that is not known to have run.
	Span *Span `json:"span"`
}

// Span is one bar of the route's time.
type Span struct {
	From time.Time `json:"from"`
	// To is when the snapshot was taken while Open, and for an unknown outcome when Reel learned
	// of it.
	To      time.Time `json:"to"`
	Open    bool      `json:"open"`
	Outcome string    `json:"outcome"`
}

// Outside is a stage of the route that happens outside Reel.
type Outside struct {
	Name string `json:"name"`
	// Signal is what ends it.
	Signal string `json:"signal"`
	// Wait names its wait for the press that ends it. Before the stage began it is 0, and Span null.
	Wait int64 `json:"wait"`
	Span *Span `json:"span"`
	// Stuck says why the approval it waits for is not read any more: "over" with the pull request, or
	// "unread". "" while it may still come, and for a stage of another signal.
	Stuck string `json:"stuck"`
}

// Sum is a metric added up over finished attempts. Value is null when nothing was counted.
type Sum = acts.Sum

type Times = acts.Times

// loaded is a run with the records its node panel is made from.
type loaded struct {
	Run
	nodes []nodes.Node
	// sent is the digest of what the ship stage wrote, "" when there is nothing of it.
	sent string
	// criteria is the digest of the document the criteria are read from, after the snapshot.
	criteria     string
	attempts     map[string][]nodes.Attempt
	observations []journal.Observation
}

// lastChange is the digest of the change the run wrote last: a repair writes another.
func lastChange(tx nodes.Tx, made []nodes.Node) (string, error) {
	for _, n := range slices.Backward(made) {
		if n.Output == "" {
			continue
		}
		a, err := tx.Artifact(n.Output)
		if err != nil || a.Kind == artifacts.Change {
			return a.Digest, err
		}
	}
	return "", nil
}

func loadRun(tx nodes.Tx, run nodes.Run, now time.Time) (l loaded, err error) {
	l.BaseCommit, l.ReadAt, l.Reach = run.BaseCommit, now, string(run.Reach)
	if l.Run.Run, err = frame.NewRun(tx, run); err != nil {
		return l, err
	}
	if l.Run.Runs, err = frame.RunsOf(tx, run.Project, run.Task); err != nil {
		return l, err
	}
	if l.nodes, err = tx.Nodes(run.ID); err != nil {
		return l, err
	}
	l.Depth = string(run.Route.Depth)
	from, why, err := nodes.Lowered(tx, run)
	if err != nil {
		return l, err
	}
	if from != "" {
		l.Lowered = &Lowered{From: string(from), Reason: why}
	}
	if err := l.loadJudged(tx, run); err != nil {
		return l, err
	}
	l.attempts = map[string][]nodes.Attempt{}
	var all []nodes.Attempt
	for _, n := range l.nodes {
		list, err := tx.Attempts(n.ID)
		if err != nil {
			return l, err
		}
		l.attempts[n.ID] = list
		all = append(all, list...)
		l.working = l.working || slices.ContainsFunc(list, func(a nodes.Attempt) bool { return !a.Status.Finished() })
	}
	if l.observations, err = tx.Observations(run.ID); err != nil {
		return l, err
	}
	l.Sums = sums(all, l.observations)
	if err := l.loadControl(tx, run); err != nil {
		return l, err
	}
	history, err := nodes.History(tx, run)
	if err != nil {
		return l, err
	}
	l.History = []Intervention{}
	for _, i := range history {
		l.History = append(l.History, Intervention{
			At: i.At, By: string(i.By), Stage: i.Stage, Kind: i.Kind, Question: i.Question, Choice: i.Choice, Reason: i.Reason, For: i.For, Cause: string(i.Cause), Client: acts.ClientName(i.Client),
		})
	}

	if l.Outside, l.Review, err = OutsideOf(tx, run, now); err != nil {
		return l, err
	}
	if err := l.loadCard(tx, run); err != nil {
		return l, err
	}
	if err := l.loadChannel(tx, run); err != nil {
		return l, err
	}
	if l.Defects, err = acts.ReadDefects(tx, run); err != nil {
		return l, err
	}

	left, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.CheckoutLeft}, Limit: 1})
	if err != nil {
		return l, err
	}
	if len(left) > 0 {
		l.Left = left[0].Reason
	}

	merge, err := tx.RunEvents(nodes.EventFilter{Run: run.ID,
		Types: []string{nodes.PullMerged, nodes.PullLeft, nodes.PullAgain, nodes.PullUnwatched}, Limit: 1})
	if err != nil {
		return l, err
	}
	if len(merge) > 0 && merge[0].Type != nodes.PullAgain {
		l.Merge = &Merge{Merged: merge[0].Type == nodes.PullMerged, Reason: merge[0].Reason,
			Next: merge[0].Type == nodes.PullUnwatched && merge[0].Reason == nodes.HandedOver}
		if l.Merge.Merged {
			task, err := tx.RunEvents(nodes.EventFilter{Run: run.ID,
				Types: []string{nodes.TaskToClose, nodes.TaskClosed, nodes.TaskLeftOpen}, Limit: 1})
			if err != nil {
				return l, err
			}
			switch {
			case len(task) == 0:
			case task[0].Type == nodes.TaskToClose:
				l.Merge.Task = "waits"
			case task[0].Type == nodes.TaskLeftOpen:
				l.Merge.Task, l.Merge.Why = "open", strings.TrimPrefix(task[0].Reason, "refused: ")
			}
		}
		// end is the one that left the pull request open, if any did.
		var end []journal.Event
		switch merge[0].Type {
		case nodes.PullLeft:
			end = merge
		case nodes.PullUnwatched:
			// "Check again" answers the end that left it open, where there is one: else it does not work.
			if end, err = tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.PullLeft}, Limit: 1}); err != nil {
				return l, err
			}
		}
		if len(end) > 0 {
			again, err := acts.OffersAgain(tx, run, end[0].Reason)
			if err != nil {
				return l, err
			}
			if again {
				l.Merge.Left = end[0].Seq
			}
		}
	}
	done, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"node." + string(nodes.NodeCompleted)}})
	if err != nil {
		return l, err
	}
	for _, e := range done {
		for _, n := range l.nodes {
			if n.ID == e.Node && n.Stage == process.Ship && n.Output != "" {
				out, err := tx.Artifact(n.Output)
				if err != nil {
					return l, err
				}
				// A refusal of the project's scripts sent nothing.
				if out.Kind != artifacts.PullRequest {
					continue
				}
				l.MergeSince = &e.RecordedAt
				l.sent = out.Digest
			}
		}
	}

	if l.sent != "" {
		own, err := nodes.OwnChecksOf(tx, run.ID)
		if err != nil {
			return l, err
		}
		if !own.All() {
			l.Own = &OwnChecks{Known: own.Known, Ran: own.Ran, Without: own.Without}
		}
	}

	standing, err := nodes.PullOf(tx, run.ID)
	if err != nil {
		return l, err
	}
	if standing.Waits() && l.AsksMerge {
		l.Asked = &Asked{Commit: standing.Commit}
		if n := len(standing.Updates); n > 0 {
			l.Asked.Updated, l.Asked.held = true, standing.Updates[n-1].Held
		}
		if l.Asked.Left, err = nodes.LeftOf(tx, run.ID); err != nil {
			return l, err
		}
		if l.Asked.Conflict, err = nodes.Resolves(tx, run); err != nil {
			return l, err
		}
		if l.Asked.Conflict {
			if l.Asked.change, err = lastChange(tx, l.nodes); err != nil {
				return l, err
			}
		}
		if l.Asked.MacOnly, err = nodes.MacOnlyOf(tx, run.ID); err != nil {
			return l, err
		}
		if l.Asked.Unproven, err = nodes.OpenOf(tx, run.ID); err != nil {
			return l, err
		}
		named, err := nodes.NamedOf(tx, run.ID)
		if err != nil {
			return l, err
		}
		for _, row := range named {
			l.Asked.Proven = append(l.Asked.Proven, Proven{row.What, row.Check})
		}
	}
	// One that was left open was not merged, and of one that is asked the question says it.
	if !standing.Left && l.Asked == nil {
		if l.Unchecked, err = nodes.UncheckedOf(tx, run.ID); err != nil {
			return l, err
		}
	}
	// A yes to a commit that was updated since is still where the wait counts from.
	if !standing.Answered.IsZero() {
		l.MergeSince = &standing.Answered
	}
	l.Allowed = !standing.Yes.IsZero()
	if l.OneYes, err = nodes.OneYes(tx, run.ID, standing); err != nil {
		return l, err
	}
	if l.Scripts, err = loadScripts(tx, run); err != nil {
		return l, err
	}
	l.Held = standing.Held && !standing.Ended

	events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"run.", "attempt."}})
	if err != nil {
		return l, err
	}
	t := nodes.TimesOf(events, now)
	l.Times = acts.TimesFrom(t)
	spans, waits := map[string]*Span{}, map[string][]Span{}
	for _, s := range t.Spans {
		out := Span{From: s.From, To: s.To, Open: s.Open, Outcome: string(s.Outcome)}
		if s.Attempt != "" {
			spans[s.Attempt] = &out
			continue
		}
		// A pause is no wait for the person, and draws no bar.
		if s.Paused {
			if s.Open && l.Pause != nil {
				l.Pause.Since = &s.From
			}
			continue
		}
		at := s.Node
		if at == "" && len(l.nodes) > 0 {
			at = l.nodes[len(l.nodes)-1].ID
		}
		waits[at] = append(waits[at], out)
	}

	if l.Findings, err = loadFindings(tx, run); err != nil {
		return l, err
	}

	if l.Approved, err = loadApproved(tx, run); err != nil {
		return l, err
	}

	given, err := givenOf(tx, l.nodes)
	if err != nil {
		return l, err
	}
	project, err := tx.Project(run.Project)
	if err != nil {
		return l, err
	}
	// A record that cannot be read starts nothing, so the route's own is shown.
	chosen, unread := nodes.ModelsOf(project.Models)
	l.Stages = []Stage{}
	taken, err := frame.Taken(tx, run, l.nodes)
	if err != nil {
		return l, err
	}
	var earlier map[string]executors.Executor
	if len(taken) > 0 {
		if earlier, err = ranBefore(tx, run); err != nil {
			return l, err
		}
	}
	for _, stage := range acts.Stages(run.Route, l.nodes) {
		s := Stage{
			Name: stage.Name, Reads: []string{}, Writes: string(stage.Output), Executor: Executor(stage.Executor),
			Nodes: []NodeBrief{}, Before: taken[stage.Name],
		}
		if e, ok := earlier[wroteBy(stage.Output, stage.Name)]; ok && s.Before {
			s.Executor = Executor(e)
		}
		if unread == nil && !s.Before && !run.Status.Finished() {
			s.Executor = Executor(chosen.Executor(run.Kind(), stage.Name, stage.Executor))
		}
		for _, kind := range stage.Inputs {
			s.Reads = append(s.Reads, string(kind))
		}
		for j, n := range l.nodes {
			if n.Stage != stage.Name {
				continue
			}
			// A node that has not begun, as after "Repeat", will begin on what is chosen now: the
			// panel of the node is told it too.
			carried := l.Continues != "" && j == 0
			if len(l.attempts[n.ID]) == 0 && !carried && unread == nil && !run.Status.Finished() {
				n.Executor = chosen.Executor(run.Kind(), stage.Name, stage.Executor)
				l.nodes[j].Executor = n.Executor
			}
			if len(l.attempts[n.ID]) > 0 || carried || !run.Status.Finished() {
				s.Executor = Executor(n.Executor)
			}
			brief := NodeBrief{
				ID: n.ID, Status: l.shown(n), From: l.grewFrom(n),
				Given: append([]Given{}, given[n.ID]...), Attempts: []RouteAttempt{}, Waits: append([]Span{}, waits[n.ID]...),
				Sums: sums(l.attempts[n.ID], l.observations), MaxAttempts: n.MaxAttempts,
				Carried: carried,
			}
			if n.Output != "" {
				out, err := tx.Artifact(n.Output)
				if err != nil {
					return l, err
				}
				brief.Wrote = string(out.Kind)
			}
			for _, a := range l.attempts[n.ID] {
				brief.Attempts = append(brief.Attempts, RouteAttempt{
					ID: a.ID, Number: a.Number, Status: string(a.Status), Kind: string(a.Failure.Kind),
					Sums: sums([]nodes.Attempt{a}, l.observations), Span: spans[a.ID],
				})
			}
			s.Nodes = append(s.Nodes, brief)
		}
		l.Stages = append(l.Stages, s)
	}
	return l, nil
}

// ranBefore is, by kind of artifact, the executor of the node that wrote the last one in the runs this
// one replaced (wroteBy).
func ranBefore(tx nodes.Tx, run nodes.Run) (map[string]executors.Executor, error) {
	out := map[string]executors.Executor{}
	for id := run.Previous; id != ""; {
		previous, err := tx.Run(id)
		if err != nil {
			return nil, err
		}
		made, err := tx.Nodes(id)
		if err != nil {
			return nil, err
		}
		for _, n := range slices.Backward(made) {
			if n.Output == "" {
				continue
			}
			a, err := tx.Artifact(n.Output)
			if err != nil {
				return nil, err
			}
			by := wroteBy(a.Kind, n.Stage)
			if _, ok := out[by]; !ok {
				out[by] = n.Executor
			}
		}
		id = previous.Previous
	}
	return out, nil
}

// wroteBy names what a stage left for a run that takes it over. A result is taken over by its kind, and a
// stage of another name may have written it; but each review is of its own stage.
func wroteBy(kind artifacts.Kind, stage string) string {
	if kind == artifacts.Review {
		return string(kind) + " " + stage
	}
	return string(kind)
}

// givenOf is, by node, the artifacts no node of the run wrote, each at the first node that received it.
func givenOf(tx nodes.Tx, made []nodes.Node) (map[string][]Given, error) {
	known := map[string]bool{}
	for _, n := range made {
		known[n.Output] = true
	}
	out := map[string][]Given{}
	for _, n := range made {
		for _, id := range n.Inputs {
			if known[id] {
				continue
			}
			known[id] = true
			a, err := tx.Artifact(id)
			if err != nil {
				return nil, err
			}
			out[n.ID] = append(out[n.ID], Given{ID: a.ID, Kind: string(a.Kind)})
		}
	}
	return out, nil
}

// loadControl reads what was asked of the run: to pause it, or to stop its stage.
func (l *loaded) loadControl(tx nodes.Tx, run nodes.Run) error {
	asked, err := acts.ReadControl(tx, run, l.nodes, l.attempts)
	if err != nil {
		return err
	}
	if asked.Pause != nil {
		l.Pause = &Pause{Said: word(asked.Pause.Said), Honoured: asked.Pause.Honoured}
	}
	l.Stoppable = asked.Stoppable
	if asked.Stopped != nil {
		stopped := word(*asked.Stopped)
		l.Stopped = &stopped
	}
	return nil
}

// shown is the status of a node as the page says it. Between two attempts of a paused run its node is
// under way, and nothing of it runs.
func (l *loaded) shown(n nodes.Node) string {
	if l.Pause != nil && l.Pause.Honoured && n.Status == nodes.NodeRunning {
		return string(nodes.NeedPaused)
	}
	return string(n.Status)
}

// word is what was said, as the page names who said it.
func word(said acts.Said) Said {
	by := said.By
	if by == string(journal.Person) {
		by = "you"
	}
	return Said{By: by, Client: said.Client, At: said.At, Why: said.Why}
}

// loadJudged reads who gave the run its class, the runs around it and where its criteria stand.
func (l *loaded) loadJudged(tx nodes.Tx, run nodes.Run) error {
	said, ok, err := nodes.Judged(tx, run)
	if err != nil {
		return err
	}
	if ok {
		by := "agent"
		switch {
		case said.By == journal.ExternalEdit:
			by = "file"
		// A person who agreed with the agent chose nothing of their own.
		case said.By == journal.Person && len(said.Options) > 0 && said.Options[0] != said.Choice:
			by = "person"
		}
		l.Judged = &Judged{Class: said.Choice, Reason: said.Reason, By: by}
	}
	if run.Previous != "" {
		previous, err := tx.Run(run.Previous)
		if err != nil {
			return err
		}
		if previous.Class == "" {
			l.Previous = previous.ID
		}
		if on, err := nodes.ContinuedOnFresh(tx, previous.ID); err != nil {
			return err
		} else if on {
			l.Continues = previous.ID
		}
		if is, err := nodes.Resolves(tx, run); err != nil {
			return err
		} else if is {
			l.Resolves = previous.ID
		}
	}
	if run.Status == nodes.RunCompleted {
		runs, err := tx.Runs(nodes.RunFilter{Project: run.Project, Task: run.Task})
		if err != nil {
			return err
		}
		for _, next := range runs {
			if next.Previous != run.ID {
				continue
			}
			if is, err := nodes.Resolves(tx, next); err != nil {
				return err
			} else if is {
				l.ResolvedBy = next.ID
			}
		}
	}
	if run.Status == nodes.RunSuperseded {
		if l.Next, err = nodes.Successor(tx, run); err != nil {
			return err
		}
	}
	spec, brief, err := nodes.CriteriaFrom(tx, run)
	if err != nil {
		return err
	}
	l.Run.Criteria = Criteria{Items: []string{}, Source: "brief"}
	l.criteria = brief.Digest
	if spec.ID != "" {
		l.Run.Criteria.Source, l.criteria = string(spec.Kind), spec.Digest
	}
	return nil
}

// grewFrom is the node n grew out of. The first of a run that followed the judging of its class is
// a first time, not a repeat of the judging.
func (l *loaded) grewFrom(n nodes.Node) string {
	if l.Previous != "" && !slices.ContainsFunc(l.nodes, func(x nodes.Node) bool { return x.ID == n.From }) {
		return ""
	}
	return n.From
}

// The sums of the page are those a tool is told of a run.
var sums, tokens = acts.Sums, acts.Tokens
