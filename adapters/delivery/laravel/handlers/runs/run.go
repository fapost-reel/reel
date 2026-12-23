package runs

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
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
	// Lowered says from what class the work came down, null when it did not.
	Lowered    *Lowered `json:"lowered"`
	BaseCommit string   `json:"baseCommit"`
	// ReadAt is when these figures were read: what still runs or waits counts on from it.
	ReadAt time.Time `json:"readAt"`
	// Stages are all of the route, those not started included.
	Stages []Stage `json:"stages"`
	// Findings are what review found, what blocks first.
	Findings []Finding `json:"findings"`
	Sums     []Sum     `json:"sums"`
	Times    Times     `json:"times"`
	// Cancelling says that a cancel is recorded and the run has not ended yet.
	Cancelling bool `json:"cancelling"`
	// Left says what a manual run left in the main checkout, and why; "" when nothing.
	Left string `json:"left"`
	// Reach is the level the run was started under.
	Reach string `json:"reach"`
	// MergeSince is what the wait for a merge counts from: the end of the ship stage, or the
	// person's last yes; null before there is either.
	MergeSince *time.Time `json:"mergeSince"`
	// Allowed says that the person said yes to the merge.
	Allowed bool `json:"allowed"`
	// Asked is what the person is asked about merging; null while they are not.
	Asked *Asked `json:"asked"`
	// Merge says how the wait for a merge ended; null while it has not.
	Merge *Merge `json:"merge"`
}

// Asked is the pull request a person is asked whether to merge, at the commit they are asked about.
type Asked struct {
	Commit string `json:"commit"`
	// Number and URL are "" and 0 when what was sent cannot be read.
	Number int    `json:"number"`
	URL    string `json:"url"`
	// Version is not known either then.
	Version Version `json:"version"`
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
	sent         string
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
	l.attempts = map[string][]nodes.Attempt{}
	var all []nodes.Attempt
	for _, n := range l.nodes {
		list, err := tx.Attempts(n.ID)
		if err != nil {
			return l, err
		}
		l.attempts[n.ID] = list
		all = append(all, list...)
	}
	if l.observations, err = tx.Observations(run.ID); err != nil {
		return l, err
	}
	l.Sums = sums(all, l.observations)

	left, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.CheckoutLeft}, Limit: 1})
	if err != nil {
		return l, err
	}
	if len(left) > 0 {
		l.Left = left[0].Reason
	}

	merge, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{nodes.PullMerged, nodes.PullLeft}, Limit: 1})
	if err != nil {
		return l, err
	}
	if len(merge) > 0 {
		l.Merge = &Merge{Merged: merge[0].Type == nodes.PullMerged, Reason: merge[0].Reason}
	}
	done, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"node." + string(nodes.NodeCompleted)}})
	if err != nil {
		return l, err
	}
	for _, e := range done {
		for _, n := range l.nodes {
			if n.ID == e.Node && n.Stage == process.Ship {
				l.MergeSince = &e.RecordedAt
				if n.Output == "" {
					continue
				}
				out, err := tx.Artifact(n.Output)
				if err != nil {
					return l, err
				}
				l.sent = out.Digest
			}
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
	}
	// A yes to a commit that was updated since is still where the wait counts from.
	if !standing.Answered.IsZero() {
		l.MergeSince = &standing.Answered
	}
	l.Allowed = !standing.Yes.IsZero()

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
		at := s.Node
		if at == "" && len(l.nodes) > 0 {
			at = l.nodes[len(l.nodes)-1].ID
		}
		waits[at] = append(waits[at], out)
	}

	if l.Findings, err = loadFindings(tx, run); err != nil {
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
				ID: n.ID, Status: string(n.Status), From: n.From,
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
