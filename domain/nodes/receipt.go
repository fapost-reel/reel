package nodes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
)

// Jig reads a task as reviewed from two files of its folder: the ledger of findings and the receipt
// of what the review read. Reel's records are the truth of both and the files their mirror, written
// after the transaction that moved them: no git and no file is touched inside one.

// How the writing of a run's review files went.
const (
	ReviewWritten    = "task.review_written"
	ReviewNotWritten = "task.review_not_written"
)

// upTo is what an event says of the ledger: the number of the last row of the findings in it.
const upTo = "findings up to %d"

// readingLimit bounds the reading of what a review read: other runs wait for their files meanwhile,
// and the daemon's stop does not cut it.
const readingLimit = time.Minute

// writing keeps to one writing of review files at a time. It stands outside Engine, which is copied.
var writing sync.Mutex

// signing is a review a receipt may be signed for: what it read, when its last reader ended, and
// Jig's names of the route's readers.
type signing struct {
	node   string
	at     time.Time
	read   artifacts.ChangeContent
	stages []string
	// before is the change as its readers had it, on the base of the run they read it in, where that
	// is another than the run's: a run continued on a newer commit. Zero otherwise.
	before artifacts.ChangeContent
	// approved are the texts a person or Reel said yes to, on a gated route.
	approved map[string][]byte
}

// reviewFacts is what the records say the files of a run's task are to hold.
type reviewFacts struct {
	run      Run
	root     string
	findings []jigformat.LedgerFinding
	sign     *signing
	// state names what of the records the ledger then mirrors, said is the run's last event of it.
	state string
	said  journal.Event
}

// receiptOf is what an event adds to the state when a receipt of the reading stands in the folder.
func receiptOf(s *signing) string {
	if s == nil {
		return ""
	}
	return ", receipt of " + s.node
}

// signedOwn reports whether the journal says that the folder holds the receipt of the reading there
// is to sign now.
func (f reviewFacts) signedOwn() bool {
	return f.sign != nil && f.said.Type == ReviewWritten && strings.Contains(f.said.Reason+";", receiptOf(f.sign)+";")
}

// writeReview writes the files of a run's task from the records. A run without a ledger has none.
// What was written already is not written again, unless again asks for it, after a crash that may
// have come between the two files. A failure never reaches the caller: the journal says it, without
// the path or the words of the error, and Recover tries again.
func (e *Engine) writeReview(ctx context.Context, run string, again bool) {
	writing.Lock()
	defer writing.Unlock()
	f, err := e.reviewFacts(ctx, run)
	if err != nil {
		e.saidOfReview(ctx, f, ReviewNotWritten, "the records of the review cannot be read")
		return
	}
	whole := f.state + receiptOf(f.sign)
	written := f.said.Type == ReviewWritten && (f.said.Reason == whole || strings.HasPrefix(f.said.Reason, whole+";"))
	if len(f.findings) == 0 && f.sign == nil || written && !again {
		return
	}
	var receipt *jigformat.Receipt
	problem := ""
	if f.sign != nil {
		bounded, done := context.WithTimeout(ctx, readingLimit)
		defer done()
		switch receipt, err = e.receipt(bounded, f); {
		case err == nil:
			receipt.Anew = f.said.Type == ReviewNotWritten
		// Whatever was not found, a commit, a document: it is the reading that failed. A task that is
		// gone is told below by the writing itself.
		case errors.Is(err, errOtherDocuments):
			problem = errOtherDocuments.Error() + ", so there is no receipt"
		case errors.Is(bounded.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
			problem = "reading what the review read took too long, so there is no receipt"
		default:
			problem = "what the review read cannot be taken from git or the knowledge, so there is no receipt"
		}
	}
	kept, err := e.Tasks.WriteReview(f.root, f.run.Task, f.findings, receipt)
	stands, another := receipt != nil, errors.Is(err, ErrReceiptKept)
	if another {
		stands, err = false, nil
	}
	switch {
	case errors.Is(err, ErrNotFound):
		problem = "the task is not there"
	case errors.Is(err, ErrFileChanged):
		problem = "the files were changed by somebody else at each try"
	case err != nil:
		problem = "the files of the task cannot be written"
	}
	if problem != "" {
		e.saidOfReview(ctx, f, ReviewNotWritten, problem)
		return
	}
	reason := f.state
	if stands {
		reason += receiptOf(f.sign)
	}
	if another {
		reason += "; the receipt there was signed in Jig"
	}
	if len(kept) > 0 {
		reason += "; left as edited in Jig: " + strings.Join(kept, ", ")
	}
	e.saidOfReview(ctx, f, ReviewWritten, reason)
}

// saidOfReview journals how the writing went, unless the run's last event says the same. A journal
// that cannot take it loses the event alone: the next start writes the files again.
func (e *Engine) saidOfReview(ctx context.Context, f reviewFacts, kind, reason string) {
	if f.run.ID == "" || f.said.Type == kind && f.said.Reason == reason {
		return
	}
	_ = e.write(ctx, journal.Reel, func(c *change) error { return c.event(runScope(&f.run), kind, reason) })
}

func (e *Engine) reviewFacts(ctx context.Context, run string) (f reviewFacts, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil || !r.Route.HasReReview() {
			return err
		}
		f.run = r
		p, err := tx.Project(r.Project)
		if err != nil {
			return err
		}
		f.root = p.Path
		if f.said, err = saidLast(tx, r.ID); err != nil {
			return err
		}
		rows, err := tx.Findings(r.Project, r.Task)
		if err != nil {
			return err
		}
		mirrored, err := mirrored(tx, r)
		if err != nil {
			return err
		}
		f.findings = ledgerFindings(rows, mirrored)
		last := int64(0)
		for _, row := range rows {
			last = max(last, row.Seq)
		}
		f.state = fmt.Sprintf(upTo, last)
		if e.Reader == nil {
			return nil
		}
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		f.sign, err = c.signing(&r)
		return err
	})
	return f, err
}

// saidLast is the run's last event of the writing of its review files, zero while there is none.
func saidLast(tx Tx, run string) (journal.Event, error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{ReviewWritten, ReviewNotWritten}, Limit: 1})
	if err != nil || len(said) == 0 {
		return journal.Event{}, err
	}
	return said[0], nil
}

// mirrored is how far the findings of the run's task were written into its ledger, as the newest
// event of any of its runs says: the number of the last row that was in it, 0 when none says.
func mirrored(tx Tx, r Run) (last int64, err error) {
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return 0, err
	}
	for _, run := range runs {
		said, err := tx.RunEvents(EventFilter{Run: run.ID, Types: []string{ReviewWritten}, Limit: 1})
		if err != nil {
			return 0, err
		}
		for _, ev := range said {
			var seq int64
			if _, err := fmt.Sscanf(ev.Reason, upTo, &seq); err == nil {
				last = max(last, seq)
			}
		}
	}
	return last, nil
}

// ledgerFindings are the findings of a task's rows as a ledger takes them, in order of number, each
// with the state it had when the rows up to mirrored were written.
func ledgerFindings(rows []Finding, mirrored int64) []jigformat.LedgerFinding {
	states := map[string][]jigformat.LedgerState{}
	since := map[string]int{}
	for _, f := range rows {
		if f.Seq <= mirrored {
			since[f.ID] = len(states[f.ID])
		}
		s := jigformat.LedgerState{Severity: f.Severity, Status: string(f.Status), Where: f.Where, Summary: f.Summary,
			Reason: f.Reason, Date: f.At.Local().Format(time.DateOnly)}
		// Jig's words for who found it, and nothing for any other.
		if f.FoundBy == "review" || f.FoundBy == "verify" {
			s.Finder = f.FoundBy
		}
		if f.Round > 0 {
			s.Round = strconv.Itoa(f.Round)
		}
		states[f.ID] = append(states[f.ID], s)
	}
	var out []jigformat.LedgerFinding
	for _, id := range slices.SortedFunc(maps.Keys(states), func(a, b string) int { return number(a) - number(b) }) {
		out = append(out, jigformat.LedgerFinding{ID: id, States: states[id], Since: since[id]})
	}
	return out
}

// signing is the review to sign for a run, nil while there is none. The run is the task's last that counts,
// neither cancelled, failed nor replaced, and has ended or stands past the last reader of its route
// at a stage that neither writes nor reads the change. Nothing blocks, and the change read last is
// the one written last.
func (c *change) signing(r *Run) (*signing, error) {
	switch r.Status {
	case RunCancelled, RunFailed, RunSuperseded:
		return nil, nil
	}
	runs, err := c.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return nil, err
	}
	if last, err := LastCounted(c, runs); err != nil || last.ID != r.ID {
		return nil, err
	}
	out, lastReader := &signing{}, -1
	for i, s := range r.Route.Stages {
		if s.Output != artifacts.Review {
			continue
		}
		lastReader = i
		if name := jigStage(r.Route, s.Name); name == "review" || name == "architecture-review" {
			out.stages = append(slices.DeleteFunc(out.stages, func(x string) bool { return x == name }), name)
		}
	}
	if lastReader < 0 || len(out.stages) == 0 {
		return nil, nil
	}
	if r.Status != RunCompleted {
		n, err := c.lastNode(r.ID)
		if err != nil {
			return nil, err
		}
		stage, at := r.Route.Stage(n.Stage)
		if at <= lastReader || stage.Output == artifacts.Change || stage.Output == artifacts.Review {
			return nil, nil
		}
	}
	list, err := ledger(c, *r, nil)
	if err != nil || blocking(list) {
		return nil, err
	}
	steps, err := c.history(r)
	if err != nil {
		return nil, err
	}
	read, err := c.asRead(steps)
	if err != nil || read.Tree == "" {
		return nil, err
	}
	for _, s := range steps {
		if s.made.Kind == artifacts.Review {
			out.node, out.at = s.ID, s.made.CreatedAt
		}
	}
	out.read = read
	for _, s := range slices.Backward(steps) {
		if s.made.Kind == artifacts.Change {
			written, err := c.changeOf(s.made)
			if err != nil || !sameChange(read, written) {
				return nil, err
			}
			if read.Base != r.BaseCommit {
				out.before, out.read = read, written
			}
			break
		}
	}
	// The receipt pins what was approved, from Reel's records and not from the files: so it does not
	// matter when they are written, and one that is missing or was changed since reads as stale.
	if r.Route.Gated() {
		g, err := GateOf(c.Tx, r.ID)
		if err != nil || g.Design.ID == "" {
			return out, err
		}
		texts, err := g.Texts(c.ctx, c.content)
		if err != nil {
			return nil, err
		}
		out.approved = gateFiles(texts)
	}
	return out, nil
}

// errOtherDocuments is why no receipt is signed for a change carried to a base on which other
// documents bind it than its readers had.
var errOtherDocuments = errors.New("the documents that bind the change are not those its readers had")

// boundTo is the change read on a base, and the knowledge that binds its files as the base has it, a
// linked file the change edited as it is now: each document with the object a receipt pins.
func (e *Engine) boundTo(ctx context.Context, root string, task TaskFiles, base string, of artifacts.ChangeContent) (Reading, []string, error) {
	reading, err := e.Reader.Reading(ctx, root, base, of.Tree, of.Patch)
	if err != nil {
		return reading, nil, err
	}
	known, err := e.Source.Knowledge(ctx, root, base)
	if err != nil {
		return reading, nil, err
	}
	// Jig chooses by what the change left in a document and pins what the base had; a document the
	// change added it skips.
	known.Docs = maps.Clone(known.Docs)
	for doc, content := range reading.Edited {
		if _, had := known.Docs[doc]; had {
			known.Docs[doc] = content
		}
	}
	bound, err := knowledge.Bound(known, reading.Files, task.Domains)
	if err != nil {
		return reading, nil, err
	}
	var docs []string
	for _, doc := range bound {
		if slices.Contains(reading.Gone, doc) {
			continue
		}
		object, changed := reading.Objects[path.Clean(doc)]
		switch {
		case !changed:
			object = known.Tree[path.Clean(doc)].Object
		case object == "":
			object = "-"
		}
		docs = append(docs, fmt.Sprintf("%s %s", doc, object))
	}
	slices.Sort(docs)
	return reading, docs, nil
}

// boundAlike reports whether the same documents bind two changes of a task, each on its own base.
func (e *Engine) boundAlike(ctx context.Context, root, id string, was, now artifacts.ChangeContent) (bool, error) {
	task, err := e.Tasks.Read(root, id)
	if err != nil {
		return false, err
	}
	ctx, done := context.WithTimeout(ctx, readingLimit)
	defer done()
	_, had, err := e.boundTo(ctx, root, task, was.Base, was)
	if err != nil {
		return false, err
	}
	_, has, err := e.boundTo(ctx, root, task, now.Base, now)
	return slices.Equal(had, has), err
}

// receipt is what the review read, as Jig counts it: the change's own difference from the base, and
// the knowledge that binds its files as the base has it, a linked file the change edited as it is
// now.
func (e *Engine) receipt(ctx context.Context, f reviewFacts) (*jigformat.Receipt, error) {
	base := f.run.BaseCommit
	// First, so that a task that is gone costs no work of git.
	task, err := e.Tasks.Read(f.root, f.run.Task)
	if err != nil {
		return nil, err
	}
	reading, docs, err := e.boundTo(ctx, f.root, task, base, f.sign.read)
	if err != nil {
		return nil, err
	}
	// A receipt never says that readers saw documents they did not.
	if was := f.sign.before; was.Base != "" {
		_, had, err := e.boundTo(ctx, f.root, task, was.Base, was)
		if err != nil {
			return nil, err
		}
		if !slices.Equal(had, docs) {
			return nil, errOtherDocuments
		}
	}
	at := f.sign.at
	return &jigformat.Receipt{
		Stage: f.sign.stages[len(f.sign.stages)-1], Stages: f.sign.stages, ReviewedAt: at.Local().Format(time.DateOnly),
		Tree: reading.Tree, Diff: reading.Diff, ContextDocs: docs, MergeBase: base, BaseCommit: base, Head: base,
		// No session of Claude Code read it: a stage's agent of Reel's own did.
		Approved: f.sign.approved,
		Session:  "-", SignedAt: at.UTC().Format("2006-01-02T15:04:05Z"),
	}, nil
}

// writeReviews writes the files of each task's newest run again: those of a run under way whatever
// was said of them, those of an ended one when they were not written as the records stand.
func (e *Engine) writeReviews(ctx context.Context) error {
	newest := map[[2]string]Run{}
	if err := e.Store.Read(ctx, func(tx Tx) error {
		runs, err := connectedRuns(tx, RunFilter{})
		for _, r := range runs {
			newest[[2]string{r.Project, r.Task}] = r
		}
		return err
	}); err != nil {
		return err
	}
	for _, r := range newest {
		e.writeReview(ctx, r.ID, !r.Status.Finished())
	}
	return nil
}
