package nodestest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Contents keeps the bytes of artifacts in memory.
type Contents struct {
	mu  sync.Mutex
	all map[string][]byte
}

func (c *Contents) Put(_ context.Context, b []byte) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.all == nil {
		c.all = map[string][]byte{}
	}
	d := artifacts.Digest(b)
	c.all[d] = slices.Clone(b)
	return d, nil
}

func (c *Contents) Get(_ context.Context, d string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.all[d]; ok {
		return slices.Clone(b), nil
	}
	return nil, nodes.ErrNotFound
}

// Digest names a task's state as a fake keeps it, as the digest of the file does.
func Digest(f nodes.TaskFiles) string {
	return artifacts.Digest([]byte(string(f.Class) + " " + f.Status + " " + string(f.Depth)))
}

// Lower writes a class into a task as the adapter does, and the reasons it refuses.
func Lower(f nodes.TaskFiles, class process.Class, reason, expected string) (nodes.TaskFiles, error) {
	switch {
	case Digest(f) != expected:
		return f, nodes.ErrFileChanged
	case !class.Valid() || class < f.Class && strings.TrimSpace(reason) == "":
		return f, nodes.ErrRefused
	}
	f.Class = class
	if (class == process.T3 || class == process.T4) && f.Depth == process.Hotfix {
		f.Depth = process.Full
	}
	return f, nil
}

// Close closes a task as the adapter does with no review to show: a T2 or above and one without a
// class is a person's to close, a hotfix of T2 apart, whose route has no review.
func Close(f nodes.TaskFiles) (nodes.TaskFiles, error) {
	switch {
	case f.Status == "":
		return f, nodes.ErrNotFound
	case f.Status == "consolidated":
		return f, nil
	case f.Status == "abandoned" || f.Status == "archived" || !f.Class.Valid() ||
		f.Class >= process.T2 && !(f.Class == process.T2 && f.Depth == process.Hotfix):
		return f, nodes.ErrRefused
	}
	f.Status = "consolidated"
	return f, nil
}

// Ready marks a task ready as the adapter does, and refuses what it refuses.
func Ready(f nodes.TaskFiles) (nodes.TaskFiles, error) {
	switch {
	case f.Status == "":
		return f, nodes.ErrNotFound
	case f.Status == "ready":
		return f, nil
	case f.Status != "active":
		return f, nodes.ErrRefused
	}
	if _, err := Close(f); err != nil {
		return f, err
	}
	f.Status = "ready"
	return f, nil
}

// Reopen takes a ready task back to active as the adapter does.
func Reopen(f nodes.TaskFiles) (nodes.TaskFiles, error) {
	switch f.Status {
	case "":
		return f, nodes.ErrNotFound
	case "active":
		return f, nil
	case "ready":
		f.Status = "active"
		return f, nil
	}
	return f, nodes.ErrRefused
}

// Tasks are task folders in memory, the same for every root.
type Tasks struct {
	// Writing is called before a state is written.
	Writing func()
	// Pattern is the project's task.issue_pattern.
	Pattern string

	mu  sync.Mutex
	all map[string]nodes.TaskFiles
	// queue holds the queued tasks in the order they were filed, why says which are held back.
	queue    []queued
	why      map[string]string
	waits    map[string][]string
	queueErr error
	refused  map[string]error
	// unstartable is what a start of a task is refused with.
	// session is the task a session of Jig works on in the checkout.
	session     string
	unstartable map[string]error
	uncreatable map[string]error
	revision    int64
	asked       map[string]bool
	alter       func(string, *nodes.Queue)
	gates       map[string]gate
	review      reviewFiles
	standing    map[string]nodes.TaskStanding
	// reasons are why a task waits for another, by "task on".
	reasons map[string]string
	// unqueuable is what a batch is refused with, unabandonable an abandon.
	unqueuable    error
	unabandonable error
	notToAbandon  error
}

// gate are the files of a task's gate.
type gate struct {
	files        map[string][]byte
	answers      []string
	decision, by string
}

// SetGate refuses what the adapter refuses: a task that is not there, a design.md Reel did not
// show and a state that changed.
func (t *Tasks) SetGate(_, id string, g nodes.GateRecord) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.all[id]
	if !ok {
		return nodes.ErrNotFound
	}
	if t.gates == nil {
		t.gates = map[string]gate{}
	}
	was := t.gates[id]
	// Every file is looked at before one is written.
	for name, text := range g.Texts {
		if old := was.files[name]; old != nil && !slices.Equal(old, text) && !slices.Contains(g.Shown[name], artifacts.Digest(old)) {
			return fmt.Errorf("%w: %s of %s", nodes.ErrFileChanged, name, id)
		}
	}
	files := maps.Clone(was.files)
	if files == nil {
		files = map[string][]byte{}
	}
	for name, text := range g.Texts {
		files[name] = slices.Clone(text)
	}
	was.files = files
	for _, a := range g.Answers {
		line := a.At.UTC().Format(time.RFC3339) + " " + artifacts.Digest(a.Texts["design.md"]) + " " + a.Words
		if !slices.Contains(was.answers, line) {
			was.answers = append(was.answers, line)
		}
	}
	if g.Decision != nil {
		if Digest(f) != g.StateDigest {
			t.gates[id] = was
			return fmt.Errorf("%w: the state of %s", nodes.ErrFileChanged, id)
		}
		was.decision, was.by = g.Decision.State, g.Decision.By
	}
	t.gates[id] = was
	return nil
}

// Gate is what the files of a task's gate say: design.md, the lines of the answers, the decision
// and who made it.
func (t *Tasks) Gate(id string) (design []byte, answers []string, decision, by string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.gates[id]
	return g.files["design.md"], g.answers, g.decision, g.by
}

// GateFile is a document of a task's gate, nil while there is none.
func (t *Tasks) GateFile(id, name string) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.gates[id].files[name]
}

// SetDesign is a design.md somebody wrote.
func (t *Tasks) SetDesign(id string, design []byte) { t.SetGateFile(id, "design.md", design) }

// SetGateFile is a document of the gate somebody wrote.
func (t *Tasks) SetGateFile(id, name string, content []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gates == nil {
		t.gates = map[string]gate{}
	}
	g := t.gates[id]
	g.files = maps.Clone(g.files)
	if g.files == nil {
		g.files = map[string][]byte{}
	}
	g.files[name] = content
	t.gates[id] = g
}

type queued struct {
	id       string
	priority int
}

// Check refuses an id that has a task already, and a class Jig does not have.
func (t *Tasks) Check(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.all[n.ID]; ok {
		return nodes.ErrTaskExists
	}
	if n.Class != "" && !n.Class.Valid() {
		return nodes.ErrInvalidTask
	}
	if n.Depth == process.Hotfix && (n.Class == process.T3 || n.Class == process.T4) {
		return nodes.ErrInvalidTask
	}
	return nil
}

func (t *Tasks) Create(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.uncreatable[n.ID]; err != nil {
		return err
	}
	if t.all == nil {
		t.all = map[string]nodes.TaskFiles{}
	}
	// An unreadable pattern files the task without an issue.
	pattern, _ := jigformat.ParseIssuePattern(t.Pattern)
	brief := "# " + n.Title + "\n"
	if n.Spec != "" {
		brief += "\nSpec: " + n.Spec + "\n\n## Goal\n\n" + n.Goal + "\n"
	}
	t.all[n.ID] = nodes.TaskFiles{Brief: []byte(brief), Class: n.Class, Status: "active", Depth: n.Depth, Issue: pattern.Of(n.ID)}
	return nil
}

func (t *Tasks) Read(_, id string) (nodes.TaskFiles, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.refused[id]; err != nil {
		return nodes.TaskFiles{}, err
	}
	if f, ok := t.all[id]; ok {
		f.StateDigest = Digest(f)
		return f, nil
	}
	return nodes.TaskFiles{}, nodes.ErrNotFound
}

func (t *Tasks) SetClass(_, id string, class process.Class, reason, expected string) error {
	if t.Writing != nil {
		t.Writing()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.all[id]
	if !ok {
		return nodes.ErrNotFound
	}
	f, err := Lower(f, class, reason, expected)
	if err == nil {
		t.all[id] = f
	}
	return err
}

func (t *Tasks) List(string) ([]nodes.TaskInfo, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []nodes.TaskInfo
	for id, f := range t.all {
		// As the adapter does with a folder it cannot read.
		if t.refused[id] != nil {
			continue
		}
		title, _, _ := strings.Cut(strings.TrimPrefix(string(f.Brief), "# "), "\n")
		out = append(out, nodes.TaskInfo{ID: id, Title: title, Class: f.Class, Status: f.Status, Issue: f.Issue})
	}
	slices.SortFunc(out, func(a, b nodes.TaskInfo) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Standing is what SetStanding said, nil while nothing was said.
func (t *Tasks) Standing(string) (map[string]nodes.TaskStanding, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return maps.Clone(t.standing), nil
}

// SetStanding is what Jig's files say of a task a roadmap may name.
func (t *Tasks) SetStanding(id string, s nodes.TaskStanding) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.standing == nil {
		t.standing = map[string]nodes.TaskStanding{}
	}
	t.standing[id] = s
}

func (t *Tasks) Queue(root string) (nodes.Queue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.queueErr != nil {
		return nodes.Queue{}, t.queueErr
	}
	ordered := slices.Clone(t.queue)
	// None goes after 5.
	rank := func(p int) int {
		if p == nodes.NoPriority {
			return 6
		}
		return p
	}
	slices.SortStableFunc(ordered, func(a, b queued) int { return rank(a.priority) - rank(b.priority) })
	out := nodes.Queue{Revision: t.revision}
	for n, q := range ordered {
		f := t.all[q.id]
		item := nodes.Queued{ID: q.id, Class: f.Class, Level: "-", Priority: "-", Position: strconv.Itoa(100 * (n + 1)), Rank: n + 1, Count: len(ordered)}
		if q.priority != nodes.NoPriority {
			item.Priority = strconv.Itoa(q.priority)
		}
		switch why := t.why[q.id]; {
		case why != "":
			item.Hold, item.Why = nodes.HoldPaused, why
		case t.asked[q.id]:
			item.Hold, item.Why = nodes.HoldPaused, "a pause was asked for"
		case f.Status != "active":
			item.Hold, item.Why = nodes.HoldClosed, "its status is "+f.Status
		}
		for _, on := range t.waits[q.id] {
			state := nodes.DepNotStarted
			switch t.all[on].Status {
			case "consolidated":
				state = nodes.DepFinished
			case "abandoned":
				state = nodes.DepBroken
			}
			item.Waits = append(item.Waits, nodes.Dependency{Ref: "task:" + q.id, On: "task:" + on, State: state})
		}
		out.Items = append(out.Items, item)
	}
	if t.alter != nil {
		t.alter(root, &out)
	}
	return out, nil
}

func (t *Tasks) Enqueue(_, id string, priority int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.all[id]; !ok {
		return nodes.ErrNotFound
	}
	t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return q.id == id })
	t.queue = append(t.queue, queued{id, priority})
	t.revision++
	return nil
}

// MayAbandon says what RefuseBeforeAbandon does.
func (t *Tasks) MayAbandon(string, string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.notToAbandon
}

// RefuseBeforeAbandon makes MayAbandon say err.
func (t *Tasks) RefuseBeforeAbandon(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.notToAbandon = err
}

// Abandon gives a task up, once what RefuseAbandon says is nil.
func (t *Tasks) Abandon(_, id, _ string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unabandonable != nil {
		return t.unabandonable
	}
	f, ok := t.all[id]
	if !ok {
		return nodes.ErrNotFound
	}
	f.Status = "abandoned"
	t.all[id] = f
	return nil
}

// RefuseEnqueue makes every batch fail to reach the queue with err, until it is nil again.
func (t *Tasks) RefuseEnqueue(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unqueuable = err
}

// RefuseAbandon makes every abandon fail with err, until it is nil again.
func (t *Tasks) RefuseAbandon(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unabandonable = err
}

// MayStart refuses what MayStartAside does, and a checkout that TakeCheckout gave away.
func (t *Tasks) MayStart(root, id string) error {
	if err := t.MayStartAside(root, id); err != nil {
		return err
	}
	return t.checkoutFree()
}

// TakeCheckout lets a session of Jig work in the checkout on the task, "" for none.
func (t *Tasks) TakeCheckout(task string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.session = task
}

func (t *Tasks) checkoutFree() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session == "" {
		return nil
	}
	return &nodes.CheckoutBusy{Kind: nodes.BusySession, Task: t.session}
}

// MayStartAside refuses, as the adapter does, a task that is not there or not active, and what
// RefuseStart says.
func (t *Tasks) MayStartAside(_, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.unstartable[id]; err != nil {
		return err
	}
	f, ok := t.all[id]
	switch {
	case !ok:
		return nodes.ErrNotFound
	case f.Status != "active":
		return fmt.Errorf("%w: the status of %s is %q in Jig", nodes.ErrRefused, id, f.Status)
	}
	return nil
}

// MayStartNew refuses what RefuseStart says of the new task's id, and a checkout that is given away.
func (t *Tasks) MayStartNew(root string, n nodes.NewTask) error {
	if err := t.MayFix(root, n); err != nil {
		return err
	}
	return t.checkoutFree()
}

// MayFix refuses, as the adapter does, what RefuseStart says of the task's id.
func (t *Tasks) MayFix(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unstartable[n.ID]
}

// RefuseStart makes a start of the task fail with err, until it is nil again.
func (t *Tasks) RefuseStart(id string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unstartable == nil {
		t.unstartable = map[string]error{}
	}
	t.unstartable[id] = err
}

// ChangeQueue refuses what the adapter refuses of an edit, an unknown task, a stale revision, a
// wait and a pause. It keeps no order, and Queue shows no waits.
func (t *Tasks) ChangeQueue(_ string, c nodes.QueueChange) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c.Revision != nil && *c.Revision != t.revision {
		return nodes.ErrFileChanged
	}
	id, on := strings.TrimPrefix(c.Ref, "task:"), strings.TrimPrefix(c.On, "task:")
	if p := c.Priority; p != nil && (c.Op != "move" || *p < nodes.NoPriority || *p > 5) {
		return nodes.ErrRefused
	}
	switch c.Op {
	case "move", "depend", "request":
		if _, ok := t.all[id]; !ok {
			return nodes.ErrNotFound
		}
	}
	switch c.Op {
	case "move":
		if err := t.move(id, c); err != nil {
			return err
		}
	case "depend":
		// Itself, or a cycle.
		if t.reaches(on, id) {
			return nodes.ErrRefused
		}
		if t.waits == nil {
			t.waits = map[string][]string{}
		}
		t.waits[id] = append(t.waits[id], on)
	case "undepend":
		n := slices.Index(t.waits[id], on)
		if n < 0 {
			return nodes.ErrNotFound
		}
		t.waits[id] = slices.Delete(t.waits[id], n, n+1)
	case "request":
		if t.asked[id] {
			return nodes.ErrRefused
		}
		if t.asked == nil {
			t.asked = map[string]bool{}
		}
		t.asked[id] = true
	case "cancel":
		if !t.asked[id] {
			return nodes.ErrNotFound
		}
		delete(t.asked, id)
	case "remove":
		if !slices.ContainsFunc(t.queue, func(q queued) bool { return q.id == id }) {
			return nodes.ErrNotFound
		}
		t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return q.id == id })
		delete(t.waits, id)
	default:
		return nodes.ErrRefused
	}
	t.revision++
	return nil
}

// move keeps the place a move says, among the tasks in the order they were filed; Queue sorts
// them by priority. The lock is held.
func (t *Tasks) move(id string, c nodes.QueueChange) error {
	at := func(id string) int {
		return slices.IndexFunc(t.queue, func(q queued) bool { return q.id == id })
	}
	item, rest := queued{id, nodes.NoPriority}, slices.Clone(t.queue)
	if n := at(id); n >= 0 {
		item, rest = t.queue[n], slices.Delete(rest, n, n+1)
	}
	if c.Priority != nil {
		item.priority = *c.Priority
	}
	anchor := strings.TrimPrefix(c.Anchor, "task:")
	k := slices.IndexFunc(rest, func(q queued) bool { return q.id == anchor })
	switch {
	case c.Place == "top":
		k = 0
	case c.Place == "bottom":
		k = len(rest)
	case c.Place != "before" && c.Place != "after" || anchor == id:
		return nodes.ErrRefused
	case k < 0:
		return nodes.ErrNotFound
	case c.Place == "after":
		k++
	}
	t.queue = slices.Insert(rest, k, item)
	return nil
}

// reaches reports whether to is from itself or something from waits for. The lock is held.
func (t *Tasks) reaches(from, to string) bool {
	return from == to || slices.ContainsFunc(t.waits[from], func(on string) bool { return t.reaches(on, to) })
}

// Close closes a task, see Close.
func (t *Tasks) Close(_, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.closed(id)
	if err == nil {
		t.all[id] = f
	}
	return err
}

// closed is the task as Close leaves it, or why it is a person's to close.
func (t *Tasks) closed(id string) (nodes.TaskFiles, error) {
	held := t.all[id]
	for _, row := range jigformat.ParseLedger(t.review.ledgers[id]) {
		if held.Status != "consolidated" && (row.Severity == "P0" || row.Severity == "P1") && (row.Status == "open" || row.Status == "fixed") {
			return held, fmt.Errorf("%w: the %s %s of the task is %s", nodes.ErrRefused, row.Severity, row.ID, row.Status)
		}
	}
	// A T2, a T3 or a T4 whose receipt names the review Jig asks of it closes as a lower class does.
	if (held.Class == process.T3 || held.Class == process.T4) && t.gates[id].decision != "approved" {
		return held, nodes.ErrRefused
	}
	as, reviews := held, map[process.Class]string{process.T2: "review", process.T3: "architecture-review", process.T4: "review"}
	if slices.Contains(jigformat.ReceiptStages(t.review.receipts[id]), reviews[held.Class]) {
		as.Class = process.T1
	}
	f, err := Close(as)
	f.Class = held.Class
	return f, err
}

// Ready marks a task ready, see Ready: one that Close would take.
func (t *Tasks) Ready(_, id string) error {
	return t.write(id, func(f nodes.TaskFiles) (nodes.TaskFiles, error) {
		if f.Status == "active" {
			if _, err := t.closed(id); err != nil {
				return f, err
			}
			f.Status = "ready"
			return f, nil
		}
		return Ready(f)
	})
}

// Reopen takes a task back to active, see Reopen.
func (t *Tasks) Reopen(_, id string) error { return t.write(id, Reopen) }

func (t *Tasks) write(id string, as func(nodes.TaskFiles) (nodes.TaskFiles, error)) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := as(t.all[id])
	if err == nil {
		t.all[id] = f
	}
	return err
}

// Prune takes out the queued tasks that are consolidated, the working ones aside.
func (t *Tasks) Prune(_ string, dry bool, revision *int64, working []string) (nodes.Pruned, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if revision != nil && *revision != t.revision {
		return nodes.Pruned{}, nodes.ErrFileChanged
	}
	leaves := func(q queued) bool { return t.all[q.id].Status == "consolidated" && !slices.Contains(working, q.id) }
	var out nodes.Pruned
	for _, q := range t.queue {
		if leaves(q) {
			out.Removed = append(out.Removed, nodes.PrunedItem{Ref: "task:" + q.id, Status: "consolidated"})
		}
	}
	if !dry && len(out.Removed) > 0 {
		t.queue = slices.DeleteFunc(t.queue, leaves)
		t.revision++
	}
	return out, nil
}

// Alter changes every answer of Queue from now on, for what the fake does not keep: levels, waits,
// hotfixes. It is given the root of the project asked about.
func (t *Tasks) Alter(alter func(root string, q *nodes.Queue)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.alter = alter
}

// MarkHotfix says that Jig runs a task on its hotfix route.
func (t *Tasks) MarkHotfix(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	f.Depth = process.Hotfix
	t.all[id] = f
}

// Hold says why a queued task is not to be taken; "" lets it be taken again.
func (t *Tasks) Hold(id, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.why == nil {
		t.why = map[string]string{}
	}
	t.why[id] = why
}

// FailQueue makes every read of the queue fail with err, until it is nil again.
func (t *Tasks) FailQueue(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.queueErr = err
}

// FailCreate makes making the task's folder fail with err.
func (t *Tasks) FailCreate(id string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.uncreatable == nil {
		t.uncreatable = map[string]error{}
	}
	t.uncreatable[id] = err
}

// FailRead makes every read of a task fail with err, until it is nil again.
func (t *Tasks) FailRead(id string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.refused == nil {
		t.refused = map[string]error{}
	}
	t.refused[id] = err
}

// SetStatus is a status somebody wrote into a task's state.
func (t *Tasks) SetStatus(id, status string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	f.Status = status
	t.all[id] = f
}

// reviewFiles are the ledger and the receipt of a task, and what a write of them fails with.
type reviewFiles struct {
	ledgers, receipts map[string][]byte
	failure           error
}

// WriteReview mirrors the findings and signs the receipt as the adapter does, of a task that is
// there, and makes no ledger where there is nothing to write.
func (t *Tasks) WriteReview(_, id string, findings []jigformat.LedgerFinding, receipt *jigformat.Receipt) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.review.failure != nil {
		return nil, t.review.failure
	}
	if _, ok := t.all[id]; !ok {
		return nil, nodes.ErrNotFound
	}
	before, had := t.review.ledgers[id]
	merged, kept := jigformat.MergeLedger(before, findings)
	var another error
	if receipt != nil {
		signed := *receipt
		was, after := "-", "-"
		if had {
			was = jigformat.BlobHash(signed.Tree, before)
		}
		if had || len(merged) > 0 {
			after = jigformat.BlobHash(signed.Tree, merged)
		}
		signed.Design, signed.Findings = "-", after
		if signed.Approved != nil {
			signed.Design = pinned(signed.Tree, signed.Approved)
		}
		if t.review.receipts == nil {
			t.review.receipts = map[string][]byte{}
		}
		t.review.receipts[id] = jigformat.SignReceipt(t.review.receipts[id], signed, was)
		if !jigformat.Holds(t.review.receipts[id], signed) {
			another = nodes.ErrReceiptKept
		}
	}
	if had || len(merged) > 0 {
		if t.review.ledgers == nil {
			t.review.ledgers = map[string][]byte{}
		}
		t.review.ledgers[id] = merged
	}
	return kept, another
}

// pinned names the approved texts in a receipt: the design alone by its own hash.
func pinned(like string, texts map[string][]byte) string {
	all := []byte{}
	for _, name := range []string{"design.md", "spec.md", "alternatives.md"} {
		all = append(all, texts[name]...)
	}
	return jigformat.BlobHash(like, all)
}

func (t *Tasks) LastFinding(_, id string) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return jigformat.LastFinding(t.review.ledgers[id]), nil
}

func (t *Tasks) Ledgers(string) (map[string][]jigformat.LedgerRow, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string][]jigformat.LedgerRow{}
	for id, file := range t.review.ledgers {
		out[id] = jigformat.ParseLedger(file)
	}
	return out, nil
}

// Files are the ledger and the receipt of a task, nil where there is none.
func (t *Tasks) Files(id string) (ledger, receipt []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.review.ledgers[id]), slices.Clone(t.review.receipts[id])
}

// SetLedger is a ledger somebody else wrote.
func (t *Tasks) SetLedger(id string, ledger []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.review.ledgers == nil {
		t.review.ledgers = map[string][]byte{}
	}
	t.review.ledgers[id] = slices.Clone(ledger)
}

// FailReview makes every writing of a ledger and a receipt fail with err, until it is nil again.
func (t *Tasks) FailReview(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.review.failure = err
}

// SetDomains names the areas of a task, as a person does in its file while a run goes on.
func (t *Tasks) SetDomains(id string, domains ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	f.Domains = domains
	t.all[id] = f
}

// IssuePattern reads Pattern as the adapter reads the file.
func (t *Tasks) IssuePattern(string) (jigformat.IssuePattern, error) {
	return jigformat.ParseIssuePattern(t.Pattern)
}

// SetIssue puts another issue into a task's files.
func (t *Tasks) SetIssue(id, issue string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	f.Issue = issue
	t.all[id] = f
}

// CheckAll refuses as the adapter does a wait for a task that is neither in the batch nor queued,
// and a circle of waits. It keeps no levels.
func (t *Tasks) CheckAll(_ string, batch []nodes.Queueing) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.checkAll(batch)
}

// checkAll is CheckAll with the lock held.
func (t *Tasks) checkAll(batch []nodes.Queueing) error {
	waits := map[string][]string{}
	for id, on := range t.waits {
		waits[id] = slices.Clone(on)
	}
	there := map[string]bool{}
	for _, q := range t.queue {
		there[q.id] = true
	}
	for _, e := range batch {
		there[e.ID] = true
	}
	var reaches func(from, to string, seen map[string]bool) bool
	reaches = func(from, to string, seen map[string]bool) bool {
		if from == to {
			return true
		}
		if seen[from] {
			return false
		}
		seen[from] = true
		return slices.ContainsFunc(waits[from], func(on string) bool { return reaches(on, to, seen) })
	}
	for _, e := range batch {
		for _, w := range e.After {
			if !there[w.Task] || reaches(w.Task, e.ID, map[string]bool{}) {
				return fmt.Errorf("%w: %s after %s", nodes.ErrRefused, e.ID, w.Task)
			}
			waits[e.ID] = append(waits[e.ID], w.Task)
		}
	}
	return nil
}

// EnqueueAll files every task of the batch with what it waits for, or none.
func (t *Tasks) EnqueueAll(_ string, batch []nodes.Queueing) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unqueuable != nil {
		return t.unqueuable
	}
	if err := t.checkAll(batch); err != nil {
		return err
	}
	for _, e := range batch {
		if _, ok := t.all[e.ID]; !ok {
			return nodes.ErrNotFound
		}
	}
	for _, e := range batch {
		t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return q.id == e.ID })
		t.queue = append(t.queue, queued{e.ID, e.Priority})
		for _, w := range e.After {
			if t.waits == nil {
				t.waits, t.reasons = map[string][]string{}, map[string]string{}
			}
			if t.reasons == nil {
				t.reasons = map[string]string{}
			}
			t.waits[e.ID] = append(t.waits[e.ID], w.Task)
			t.reasons[e.ID+" "+w.Task] = w.Reason
		}
	}
	t.revision++
	return nil
}

// Waits are what a queued task waits for, with why.
func (t *Tasks) Waits(id string) (out []nodes.After) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, on := range t.waits[id] {
		out = append(out, nodes.After{Task: on, Reason: t.reasons[id+" "+on]})
	}
	return out
}

// Unstarted refuses a task that is not active or that Standing calls started.
func (t *Tasks) Unstarted(_, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unstarted(id)
}

func (t *Tasks) unstarted(id string) error {
	f, ok := t.all[id]
	switch {
	case !ok:
		return nodes.ErrNotFound
	case f.Status != "active" || t.standing[id].Started:
		return fmt.Errorf("%w: %s was started or is not active", nodes.ErrRefused, id)
	}
	return nil
}

// LinkSpec adds the Spec: line under the title as the adapter does, and refuses what it refuses but
// for the levels of the queue, which the fake does not keep.
func (t *Tasks) LinkSpec(_, id, spec, expected string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.all[id]
	if !ok {
		return nodes.ErrNotFound
	}
	if artifacts.Digest(f.Brief) != expected {
		return nodes.ErrFileChanged
	}
	for line := range strings.SplitSeq(string(f.Brief), "\n") {
		if strings.HasPrefix(line, "Spec: ") {
			if line == "Spec: "+spec {
				return nil
			}
			return fmt.Errorf("%w: %s names another specification", nodes.ErrRefused, id)
		}
	}
	if err := t.unstarted(id); err != nil {
		return err
	}
	title, rest, _ := strings.Cut(string(f.Brief), "\n")
	f.Brief = []byte(title + "\n\nSpec: " + spec + "\n" + rest)
	t.all[id] = f
	return nil
}

// EditBrief and ReplaceBrief serve an edit with no sections: the adapter's tests hold those.
func (t *Tasks) EditBrief(string, string, nodes.BriefEdit, string) ([]byte, []byte, error) {
	return nil, nil, nodes.ErrRefused
}

func (t *Tasks) ReplaceBrief(string, string, []byte, string) error { return nodes.ErrRefused }

// SetNotesThrough takes the word of a release and keeps nothing: the tests that read it have their own.
func (t *Tasks) SetNotesThrough(string, string, string) error { return nil }
