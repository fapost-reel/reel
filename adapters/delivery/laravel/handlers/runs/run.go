package runs

import (
	"slices"
	"time"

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
	// Lowered says from what class the work came down, null when it did not.
	Lowered    *Lowered `json:"lowered"`
	BaseCommit string   `json:"baseCommit"`
	// ReadAt is when these figures were read: what still runs or waits counts on from it.
	ReadAt time.Time `json:"readAt"`
	// Stages are all of the route, those not started included.
	Stages []Stage `json:"stages"`
	// Outside are the stages that people carry out outside Reel once the run sent its pull request.
	Outside []Outside `json:"outside"`
	// Findings are what review found, what blocks first.
	Findings []Finding `json:"findings"`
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
	// Asked is what the person is asked about merging; null while they are not.
	Asked *Asked `json:"asked"`
	// Own is what is known of the checks Reel ran itself, null when it ran them all or nothing is sent.
	Own *nodes.OwnChecks `json:"own"`
	// Merge says how the wait for a merge ended; null while it has not.
	Merge *Merge `json:"merge"`
	// Scripts are the project's scripts of the run's merge; null when there are none.
	Scripts *mergeScripts `json:"scripts"`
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
}

// Said is a person's word on a run, or Reel's own.
type Said struct {
	// By is "you" or "reel".
	By  string    `json:"by"`
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

// Pause is a request to begin nothing more. Honoured says that the run waits for it now.
type Pause struct {
	Said
	Honoured bool `json:"honoured"`
	// Since is when the run began to wait for it, null before.
	Since *time.Time `json:"since"`
}

type Stoppable struct {
	Attempt string `json:"attempt"`
	Node    string `json:"node"`
	Asked   bool   `json:"asked"`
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
	// Updated says that the commit is not the one that was sent: Reel brought the branch up to date.
	// held is that the new one raises the version or may.
	Updated bool `json:"updated"`
	held    bool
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
	// Executor is what the route names for the stage, shown while no node was made for it.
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
	// Attempts are the node's, each with what it used and when it ran; Waits are the times the
	// run waited for a person at this node.
	Attempts    []RouteAttempt `json:"attempts"`
	Waits       []Span         `json:"waits"`
	Sums        []Sum          `json:"sums"`
	MaxAttempts int            `json:"maxAttempts"`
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
}

// Sum is a metric added up over finished attempts. Value is null when nothing was counted.
type Sum struct {
	Metric   string   `json:"metric"`
	Unit     string   `json:"unit"`
	Value    *float64 `json:"value"`
	Attempts int      `json:"attempts"`
	// Missing are the attempts of which the metric, or a part of it, is not known.
	Missing int `json:"missing"`
	// Running is how many attempts have not finished, so have not reported.
	Running   int  `json:"running"`
	Estimated bool `json:"estimated"`
}

type Times struct {
	WorkMs    int64 `json:"workMs"`
	WaitingMs int64 `json:"waitingMs"`
	Running   bool  `json:"running"`
	Unknown   int   `json:"unknown"`
}

var metrics = []struct{ name, unit string }{
	{"tokens.input", "token"}, {"tokens.output", "token"},
	{"tokens.cache_read", "token"}, {"tokens.cache_write", "token"},
	{"cost", "usd"},
}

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

func loadRun(tx nodes.Tx, run nodes.Run, now time.Time) (l loaded, err error) {
	l.BaseCommit, l.ReadAt, l.Reach = run.BaseCommit, now, string(run.Reach)
	if l.Run.Run, err = frame.NewRun(tx, run); err != nil {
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
			At: i.At, By: string(i.By), Stage: i.Stage, Kind: i.Kind, Question: i.Question, Choice: i.Choice, Reason: i.Reason, For: i.For,
		})
	}

	outside, err := nodes.WaitsOf(tx, run)
	if err != nil {
		return l, err
	}
	l.Outside = []Outside{}
	for _, w := range outside {
		out := Outside{Name: w.Name, Signal: string(w.Signal), Wait: w.Seq}
		if w.Seq != 0 {
			out.Span = &Span{From: w.Began, To: w.Began.Add(w.Lasted(now)), Open: w.Open()}
		}
		l.Outside = append(l.Outside, out)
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
		l.Merge = &Merge{Merged: merge[0].Type == nodes.PullMerged, Reason: merge[0].Reason}
		switch merge[0].Type {
		case nodes.PullLeft:
			l.Merge.Left = merge[0].Seq
		case nodes.PullUnwatched:
			// "Check again" answers the end that left it open, where there is one: else it does not work.
			left, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.PullLeft}, Limit: 1})
			if err != nil {
				return l, err
			}
			if len(left) > 0 {
				l.Merge.Left = left[0].Seq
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
			l.Own = &own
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
	}
	// A yes to a commit that was updated since is still where the wait counts from.
	if !standing.Answered.IsZero() {
		l.MergeSince = &standing.Answered
	}
	l.Allowed = !standing.Yes.IsZero()
	if l.Scripts, err = loadScripts(tx, run); err != nil {
		return l, err
	}
	l.Held = standing.Held && !standing.Ended

	events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"run.", "attempt."}})
	if err != nil {
		return l, err
	}
	t := nodes.TimesOf(events, now)
	l.Times = Times{WorkMs: t.Work.Milliseconds(), WaitingMs: t.Waiting.Milliseconds(), Running: t.Running, Unknown: t.Unknown}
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

	l.Stages = []Stage{}
	taken := frame.Taken(run, l.nodes)
	for i, stage := range shown(run.Route, l.nodes) {
		s := Stage{
			Name: stage.Name, Reads: []string{}, Writes: string(stage.Output), Executor: Executor(stage.Executor),
			Nodes: []NodeBrief{}, Before: i < taken,
		}
		for _, kind := range stage.Inputs {
			s.Reads = append(s.Reads, string(kind))
		}
		for _, n := range l.nodes {
			if n.Stage != stage.Name {
				continue
			}
			brief := NodeBrief{
				ID: n.ID, Status: l.shown(n), From: l.grewFrom(n),
				Attempts: []RouteAttempt{}, Waits: append([]Span{}, waits[n.ID]...),
				Sums: sums(l.attempts[n.ID], l.observations), MaxAttempts: n.MaxAttempts,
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

// loadControl reads what a person asked of the run: to pause it, or to stop its stage.
func (l *loaded) loadControl(tx nodes.Tx, run nodes.Run) error {
	if run.Status.Finished() {
		return nil
	}
	asked, stands, err := nodes.PauseOf(tx, run)
	if err != nil {
		return err
	}
	// The pause of a conversation is nothing a person resumes: the page shows the conversation.
	talk, err := nodes.TalkOf(tx, run.ID)
	if err != nil {
		return err
	}
	if stands && !talk.Holds {
		l.Pause = &Pause{Said: word(asked), Honoured: run.Status == nodes.RunWaiting && run.Need == nodes.NeedPaused}
	}
	if len(l.nodes) == 0 {
		return nil
	}
	last := l.nodes[len(l.nodes)-1]
	attempts := l.attempts[last.ID]
	if len(attempts) == 0 {
		return nil
	}
	a := attempts[len(attempts)-1]
	asked, stop, err := nodes.StopOf(tx, run.ID, a.ID)
	switch {
	case err != nil:
		return err
	case run.Status == nodes.RunRunning && !a.Status.Finished():
		l.Stoppable = &Stoppable{Attempt: a.ID, Node: last.ID, Asked: stop}
	case run.Status == nodes.RunWaiting && run.Need == nodes.NeedStopped && stop:
		stopped := word(asked)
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

func word(d nodes.Decision) Said {
	by := "you"
	if d.By == journal.Reel {
		by = "reel"
	}
	return Said{By: by, At: d.At, Why: d.Reason}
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

// shown are the stages of the route, and the reader of a repair behind the last review once a node
// was made for it.
func shown(route process.Route, made []nodes.Node) []process.Stage {
	stage, at := route.Stage(process.ReReview)
	if !slices.ContainsFunc(made, func(n nodes.Node) bool { return n.Stage == process.ReReview }) {
		return route.Stages
	}
	return slices.Insert(slices.Clone(route.Stages), at+1, stage)
}

// sums adds up each metric over the finished attempts: one still at work has not reported yet, and
// one that ended without a number is missing from the sum, not zero in it. An attempt of Reel's own
// stage runs no model, so it has no tokens and no cost to report or to miss: where there is nothing
// else, the metric does not apply.
func sums(attempts []nodes.Attempt, observations []journal.Observation) []Sum {
	finished, modeled, own := []string{}, 0, 0
	for _, a := range attempts {
		if a.Requested.Runtime == executors.Reel {
			own++
			continue
		}
		modeled++
		if a.Status.Finished() {
			finished = append(finished, a.ID)
		}
	}
	out := []Sum{tokens(finished, observations)}
	for _, m := range metrics {
		s := journal.Add(m.name, m.unit, finished, observations)
		out = append(out, Sum{Metric: s.Metric, Unit: s.Unit, Value: s.Value, Attempts: len(finished), Missing: s.Missing, Estimated: s.Estimated})
	}
	for i := range out {
		out[i].Running = modeled - len(finished)
		if modeled == 0 {
			out[i].Attempts = own
		}
	}
	return out
}

// tokens is what went in and what came out, added attempt by attempt, so that the rows and the
// header of the page agree. An attempt that lacks one of the two is counted with the other and
// is missing. The cache is not in it.
func tokens(attempts []string, obs []journal.Observation) Sum {
	out, total, counted := Sum{Metric: "tokens", Unit: "token", Attempts: len(attempts)}, 0.0, false
	for _, id := range attempts {
		missing := false
		for _, metric := range []string{"tokens.input", "tokens.output"} {
			s := journal.Add(metric, "token", []string{id}, obs)
			if s.Value != nil {
				total += *s.Value
				counted = true
				out.Estimated = out.Estimated || s.Estimated
			}
			missing = missing || s.Missing > 0
		}
		if missing {
			out.Missing++
		}
	}
	if counted {
		out.Value = &total
	}
	return out
}
