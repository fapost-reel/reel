package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// What the runs of the demo show: every state the page has to tell apart.

const (
	model = "claude-sonnet (demo)"

	// Markup in an artifact is text on the page and never runs.
	specification = `# Prices in more than one currency

1. Keep an amount with its currency.
2. Round each currency by its own rule.

## Acceptance criteria

- AC-02: the sum of both currencies, sent once
- AC-04: the page says that it was sent

<script>alert("an artifact must not run")</script>
<img src="x" onerror="alert(1)"> **bold** stays as written.
`
	verification = "---\nresult: passed\njudged: 1\n---\n# Verification\n\n## Judged\n\n- proven | prices are shown in both currencies | 12 tests passed\n"
	// leftToCheck leaves a criterion to a check of the pull request.
	leftToCheck = "---\nresult: unproven\nchecks: none\nleft_to_ci: 1\njudged: 1\n---\n\n## Checks run by Reel\n\n" +
		"go: tests (go test): left to CI (packages shop/price: the sandbox refused them)\n\ncheck seen in CI: checks\n\n" +
		"## The agent's report\n\n## Judged\n\n- ci | AC-02, the sum of both currencies | go: tests (go test), packages shop/price | checks\n"
	knowledge = "# Knowledge\n\nNO_DURABLE_KNOWLEDGE\n"
	questions = `{"questions":[{"id":"rounding","text":"How is a half cent rounded?","options":["to even","away from zero"],` +
		`"recommended":"to even","reason":"the sums of many lines stay right"}]}`
)

// change is a made-up patch in the form the engine asks of every change.
func change() *executors.Result {
	return patched(artifacts.Change, "Amounts carry their currency now.")
}

// sentCommit is the made-up commit of what was sent.
var sentCommit = strings.Repeat("c", 40)

// sent is where a made-up run sent its work.
func sent(number int) *executors.Result {
	content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: fmt.Sprintf("https://example.invalid/shop/pull/%d", number), Number: number, Branch: "reel/demo", Commit: sentCommit,
		// A raise, so that the question about the merge shows what one looks like.
		Version: artifacts.VersionChange{Known: true, File: "package.json", Old: "1.4.0", New: "1.5.0"},
	})
	if err != nil {
		panic(err) // the constants above are wrong
	}
	return done(artifacts.PullRequest, string(content))
}

// patched is a result in the form of a change, which consolidation's knowledge has too.
func patched(kind artifacts.Kind, summary string) *executors.Result {
	return inTree(kind, "b", summary)
}

// inTree is patched with a tree of its own, as a change that a repair moved has.
func inTree(kind artifacts.Kind, tree, summary string) *executors.Result {
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: summary,
		Base:    strings.Repeat("a", 40), Tree: strings.Repeat(tree, 40),
		Patch: "--- a/README.md\n+++ b/README.md\n@@ -1,3 +1,4 @@\n # shop\n \n A project of reel-demo.\n+Prices have a currency.\n",
	})
	if err != nil {
		panic(err) // the constants above are wrong
	}
	return done(kind, string(content))
}

// used is what a subscription tells: tokens measured, the cost only estimated and the cache not
// at all.
func used(input, output float64) []journal.Measurement {
	of := func(metric, unit string, availability journal.Availability, value *float64) journal.Measurement {
		return journal.Measurement{Metric: metric, Unit: unit, Source: "demo", Availability: availability, Value: value, MethodVersion: "1"}
	}
	cost := (input + 5*output) / 1e6
	return []journal.Measurement{
		of("tokens.input", "token", journal.Measured, &input),
		of("tokens.output", "token", journal.Measured, &output),
		of("tokens.cache_read", "token", journal.Unavailable, nil),
		of("cost", "usd", journal.Estimated, &cost),
	}
}

func done(kind artifacts.Kind, content string) *executors.Result {
	return &executors.Result{
		Status: executors.Completed, Model: model, RuntimeVersion: "demo", TreeHash: "demo",
		Kind: kind, Artifact: []byte(content), Usage: used(12400, 1800),
	}
}

func failed(kind executors.ErrorKind, why string) *executors.Result {
	return &executors.Result{
		Status: executors.Failed, Model: model, RuntimeVersion: "demo",
		Failure: executors.Failure{Kind: kind, Message: why},
		// An attempt that broke off reports nothing.
		Usage: []journal.Measurement{{Metric: "tokens.output", Unit: "token", Source: "demo", Availability: journal.Unavailable, MethodVersion: "1"}},
	}
}

// stages leads a run from the node it is at through the given results.
func (d *demo) stages(run string, results ...*executors.Result) error {
	for _, result := range results {
		if err := d.attempt(run, result, "Reading the project.", "Writing the result."); err != nil {
			return err
		}
	}
	return nil
}

func (d *demo) rest() []*executors.Result {
	d.pulls++
	return []*executors.Result{
		done(artifacts.Specification, specification), change(),
		done(artifacts.Verification, verification), patched(artifacts.Knowledge, knowledge), sent(d.pulls),
	}
}

// askedAndAnswered is a person's own run: a question, the answer, on to the end, and then the
// question whether to merge what it sent, its checks having passed.
func (d *demo) askedAndAnswered(r repository) error {
	if err := d.task(r, "add-currency", "Show prices in more than one currency", process.T1); err != nil {
		return err
	}
	run, err := d.engine.StartManual(d.ctx, r.ID, "add-currency", r.commit)
	if err != nil {
		return err
	}
	if err := d.attempt(run.ID, done(artifacts.Questions, questions), "One thing is not clear."); err != nil {
		return err
	}
	if err := d.pause(); err != nil {
		return err
	}
	answer := artifacts.Answer{ID: "rounding", Choice: "away from zero", Reason: "the accountant wants it so"}
	if err := d.engine.Answer(d.ctx, run.ID, []artifacts.Answer{answer}); err != nil {
		return err
	}
	// The question about the merge names what waits for CI.
	left := done(artifacts.Verification, leftToCheck)
	left.Checked, left.Framed = true, true
	results := d.rest()
	results[2] = left
	if err := d.stages(run.ID, results...); err != nil {
		return err
	}
	return d.engine.AskMerge(d.ctx, run.ID, sentCommit)
}

func (d *demo) leftRunning(r repository) error {
	run, err := d.auto(r, nodes.Stops, "rename-cart", "Rename the cart to basket")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, done(artifacts.Specification, specification)); err != nil {
		return err
	}
	return d.attempt(run.ID, nil, "Renaming 14 files.")
}

func (d *demo) leftAsking(r repository) error {
	run, err := d.auto(r, nodes.Stops, "tax-rounding", "Fix the rounding of tax")
	if err != nil {
		return err
	}
	return d.attempt(run.ID, done(artifacts.Questions, questions), "One thing is not clear.")
}

// failedTwice runs out of attempts without stops, so the autopilot closes it.
func (d *demo) failedTwice(r repository) error {
	run, err := d.auto(r, nodes.Free, "flaky-export", "Export orders as CSV")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, done(artifacts.Specification, specification)); err != nil {
		return err
	}
	if err := d.attempt(run.ID, failed(executors.Crash, "the runtime stopped in the middle"), "Starting."); err != nil {
		return err
	}
	return d.attempt(run.ID, failed(executors.Validation, "the change is empty"), "Trying again.")
}

// decidedByItself asks without stops, so the recommendation is taken.
func (d *demo) decidedByItself(r repository) error {
	run, err := d.auto(r, nodes.Free, "tidy-logs", "Make the logs quieter")
	if err != nil {
		return err
	}
	if err := d.attempt(run.ID, done(artifacts.Questions, questions), "One thing is not clear."); err != nil {
		return err
	}
	return d.stages(run.ID, d.rest()...)
}

// lost ends with nobody knowing how.
func (d *demo) lost(r repository) error {
	run, err := d.auto(r, nodes.Stops, "sync-stock", "Sync the stock every hour")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, done(artifacts.Specification, specification)); err != nil {
		return err
	}
	return d.attempt(run.ID, &executors.Result{Status: executors.Undetermined, Model: model}, "Writing the job.")
}

// waitingToSend stops before ship: the person asked to be shown what goes out. The demo has no way
// to the forge, so the page says why it cannot show it.
func (d *demo) waitingToSend(r repository) error {
	if err := d.engine.SetReach(d.ctx, r.ID, reach.Ask); err != nil {
		return err
	}
	run, err := d.auto(r, nodes.Stops, "email-bill", "Send the bill by e-mail")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, d.rest()[:4]...); err != nil {
		return err
	}
	n, err := d.node(run.ID)
	if err != nil {
		return err
	}
	if _, _, _, err := d.engine.ClaimShip(d.ctx, n.ID, nodes.Previewed{}); err != nil {
		return err
	}
	return d.engine.SetReach(d.ctx, r.ID, reach.Default)
}

// notProven waits because a criterion cannot be proven on this Mac, whose ports the checks do not get.
func (d *demo) notProven(r repository) error {
	run, err := d.auto(r, nodes.Stops, "report-a-fault", "Report a fault from the page")
	if err != nil {
		return err
	}
	document := "---\nresult: unproven\nchecks: passed\nleft_to_ci: 1\njudged: 2\n---\n\n## Checks run by Reel\n\n" +
		"go: tests (go test): pass (the other packages)\ngo: tests (go test): left to CI (packages shop/report: the sandbox refused them)\n\n" +
		artifacts.NeedsPort + "\n\n## The agent's report\n\n## Judged\n\n" +
		"- unproven | AC-02, the report is sent once | its test opens a port, and the checks of this project get none\n" +
		"- unproven | AC-04, the page says that it was sent | nothing here can open the page\n"
	said := done(artifacts.Verification, document)
	said.Checked, said.Framed = true, true
	return d.stages(run.ID, done(artifacts.Specification, specification), change(), said)
}

// redElsewhere waits at a check that is red without the change too, so that it is continued on a mended branch.
func (d *demo) redElsewhere(r repository) error {
	_, err := d.heldByOthers(r, "round-prices", "Round the prices")
	return err
}

// continuedOnFresh goes on from such a stop on a newer commit, with the change it had.
func (d *demo) continuedOnFresh(r repository) error {
	run, err := d.heldByOthers(r, "sort-prices", "Sort the prices")
	if err != nil {
		return err
	}
	stop, err := d.engine.MayContinue(d.ctx, run.ID)
	if err != nil {
		return err
	}
	next, err := d.engine.ContinueOnFresh(d.ctx, stop, run.BaseCommit, filepath.Join(d.dir, "trees", "sort-prices"), stop.Change.Tree)
	if err != nil {
		return err
	}
	// Its verification is under way.
	if _, _, err := d.engine.Activate(d.ctx, r.ID, next.ID); err != nil {
		return err
	}
	return d.attempt(next.ID, nil)
}

// heldByOthers is a run held by a check that is red without its change too.
func (d *demo) heldByOthers(r repository, id, title string) (nodes.Run, error) {
	run, err := d.auto(r, nodes.Stops, id, title)
	if err != nil {
		return run, err
	}
	said := done(artifacts.Verification, "---\nresult: failed\nchecks: blocked\njudged: 0\n---\n\n## Checks run by Reel\n\n"+
		"go: tests (go test): blocked ("+artifacts.OldWords+": old TestSend: send_test.go:12: the server does not answer)\n\n## The agent's report\n\nThe change is done; the red check is not of it.\n")
	said.Checked, said.Framed = true, true
	return run, d.stages(run.ID, done(artifacts.Specification, specification), change(), said)
}

// suspended meets a failure that every next task would meet too.
func (d *demo) suspended(r repository) error {
	run, err := d.auto(r, nodes.Stops, "import-notes", "Import old notes")
	if err != nil {
		return err
	}
	return d.attempt(run.ID, failed(executors.Authentication, "the login has expired"))
}

// report is a review: its findings, and the verdicts on what was repaired.
func report(result string, findings []string, verdicts ...string) *executors.Result {
	list := "None\n"
	if len(findings) > 0 {
		list = "- " + strings.Join(findings, "\n- ") + "\n"
	}
	body := fmt.Sprintf("---\nresult: %s\nfindings: %d\n---\n# Review\n\n## Findings\n%s", result, len(findings), list)
	if len(verdicts) > 0 {
		body += "\n## Each repaired finding\n- " + strings.Join(verdicts, "\n- ") + "\n"
	}
	return done(artifacts.Review, body)
}

// failedReview is a T2 run that waits because two repairs did not settle what review found.
func (d *demo) failedReview(r repository) error {
	run, err := d.autoClass(r, nodes.Stops, "price-history", "Keep a history of prices", process.T2)
	if err != nil {
		return err
	}
	const lost = "F2 | not repaired | two changes in the same second still keep only one of them"
	return d.stages(run.ID,
		done(artifacts.Specification, specification), done(artifacts.Plan, "# Plan\n\n1. Add the table.\n"),
		done(artifacts.PlanCheck, "---\nfindings: 0\n---\n# Plan check\n"),
		patched(artifacts.Change, "## What changed\nPrices keep a history.\n\n## Noticed\n- P3 | prices.go:12 | the name says another thing than the value holds\n"),
		report("failed", []string{
			"P1 | internal/prices/history/retention_of_archived_products.go:118 | a price changed twice in a second keeps one of them, so the history of a product that is repriced by a script shows a price it never had and loses the one it did",
			"P2 | prices.go:58 | the history is read twice for one page",
		}),
		report("failed", []string{"P1 | export.go:12 | the export still reads the column that was renamed"}),
		inTree(artifacts.Change, "c", "## Repairs\n- F3 | fixed | the page test counts one read\n"),
		report("failed", nil, lost, "F4 | repaired | the export test fails without the repair"),
		inTree(artifacts.Change, "d", "## What changed\nThe key of the history has the time to the second.\n"),
		report("failed", nil, lost),
	)
}

func classified(class, reason string) *executors.Result {
	return done(artifacts.Classification, "---\nclass: "+class+"\nclass_reason: "+reason+"\n---\n# Class of the work\n")
}

const progressSpecification = `# Keep the reading progress

## What changes

The library stores the last page a reader has seen of a book, and opens the book there.

## Acceptance

| ID | Criterion |
|---|---|
| AC-01 | A book opened again shows the last page the reader saw. |
| AC-02 | Each reader has their own place in a book. |
| AC-03 | A book read to its end opens at the first page. |
| AC-04 | A place reached without a connection is kept once the connection is back. |
`

// classAsked is a person's own run that waits for the word on the class the agent judged.
func (d *demo) classAsked(r repository) error {
	if err := d.unjudged(r, "share-wishlist", "Let a reader share a wishlist by link",
		"A reader sends friends a link to the books they want, so that a present is easy to choose."); err != nil {
		return err
	}
	run, err := d.engine.StartManual(d.ctx, r.ID, "share-wishlist", r.commit)
	if err != nil {
		return err
	}
	return d.attempt(run.ID, classified("T2", "it adds a stored link and a page that reads it, and a revert takes both back"),
		"Weighing what a mistake would cost.")
}

// classJudged is a run of the autopilot that judged its task and went on along the route of the
// class, as far as the implementation.
func (d *demo) classJudged(r repository) error {
	if err := d.unjudged(r, "reading-progress", "Remember how far a reader got",
		"Readers lose their place when they change devices. Open a book where they left it."); err != nil {
		return err
	}
	judging, err := d.start(r, nodes.Stops, "reading-progress")
	if err != nil {
		return err
	}
	if err := d.attempt(judging.ID, classified("T2", "it changes what is stored and the two screens that read it"), "Weighing what a mistake would cost."); err != nil {
		return err
	}
	run, err := d.successor(judging)
	if err != nil {
		return err
	}
	if err := d.stages(run,
		done(artifacts.Specification, progressSpecification), done(artifacts.Plan, "# Plan\n\n1. Keep the page with the loan.\n2. Open the book there.\n"),
		done(artifacts.PlanCheck, "---\nfindings: 0\n---\n# Plan check\n")); err != nil {
		return err
	}
	return d.attempt(run, nil, "Adding the column for the last page.")
}

// classWithoutRoute judges a task T4 in a project whose own route of T4 cannot start, so nothing is
// started.
func (d *demo) classWithoutRoute(r repository) error {
	if err := d.unjudged(r, "card-payments", "Take card payments for subscriptions",
		"Readers pay a monthly subscription by card instead of by bank transfer."); err != nil {
		return err
	}
	run, err := d.start(r, nodes.Stops, "card-payments")
	if err != nil {
		return err
	}
	return d.attempt(run.ID, classified("T4", "money moves: a wrong charge is not taken back by a revert"), "Weighing what a mistake would cost.")
}

// waitingOutside sent its pull request, which was approved in the second round, and waits for the testers.
func (d *demo) waitingOutside(r repository) error {
	run, err := d.sentOutside(r, "night-theme", "Read at night with a dark theme")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	ago := func(hours float64) time.Time { return now.Add(-time.Duration(hours * float64(time.Hour))) }
	ada, bot := forge.Reviewer{Name: "ada", Kind: forge.ReviewerPerson}, forge.Reviewer{Name: "copilot", Kind: forge.ReviewerBot}
	team := forge.Reviewer{Kind: forge.ReviewerTeam}
	return d.engine.RecordReviews(d.ctx, run, forge.Reviews{
		Author: "reader", Opened: []time.Time{ago(29)}, Approved: now,
		Requests: []forge.Request{{Who: ada, At: ago(29)}, {Who: team, At: ago(29)}, {Who: bot, At: ago(29)}}, Asked: []forge.Reviewer{team},
		Reviews: []forge.Review{
			{Who: bot, At: ago(28.9), Verdict: forge.VerdictCommented, Commit: "a"}, {Who: ada, At: ago(25), Verdict: forge.VerdictChanges, Commit: "a"},
			{Who: bot, At: ago(4.9), Verdict: forge.VerdictCommented, Commit: "b"}, {Who: ada, At: now, Verdict: forge.VerdictApproved, Commit: "b"},
		},
		Pushes: []forge.Push{{At: ago(5), Before: "a", After: "b"}},
	})
}

// reviewUnread waits for an approval that Reel can no longer see.
func (d *demo) reviewUnread(r repository) error {
	run, err := d.sentOutside(r, "large-print", "Offer every book in large print")
	if err != nil {
		return err
	}
	since := time.Now().UTC().Add(-3 * time.Hour)
	bo := forge.Reviewer{Name: "bo", Kind: forge.ReviewerPerson}
	if err := d.engine.RecordReviews(d.ctx, run, forge.Reviews{
		Author: "reader", Opened: []time.Time{since}, Requests: []forge.Request{{Who: bo, At: since}}, Asked: []forge.Reviewer{bo},
	}); err != nil {
		return err
	}
	return d.engine.ReviewsUnread(d.ctx, run, "GitHub does not take the token of reader; sign it in again with: gh auth login", true)
}

// cards are two runs whose cards Reel moved: one was taken back by somebody, and the board of the other is
// not read any more.
func (d *demo) cards(r repository) error {
	declared := external.DeclaredBoard{
		Server:  external.BoardServer{Command: []string{"tracker-mcp"}, Hosts: []string{"tracker.example.com"}},
		Columns: []string{"Open", "In Progress", "In Review", "Done"}, Policy: external.Forward,
		Moves: external.BoardMoves{Started: "In Progress", Opened: "In Review", Merged: "Done"},
	}
	declared.Read.Tool, declared.Read.Arguments, declared.Read.Column = "get_issue", map[string]any{"id": "{issue}"}, "state"
	declared.Move.Tool, declared.Move.Arguments = "update_issue", map[string]any{"id": "{issue}", "state": "{column}"}
	board, err := external.BuildBoard(declared, nil)
	if err != nil {
		return err
	}
	if err := d.engine.AllowBoard(d.ctx, r.ID, board); err != nil {
		return err
	}
	for _, one := range []struct{ issue, name, title string }{{"BOOK-12", "audio-books", "Sell audio books"}, {"BOOK-15", "gift-cards", "Sell gift cards"}} {
		run, err := d.auto(r, nodes.Stops, one.issue+"-"+one.name, one.title)
		if err != nil {
			return err
		}
		files, err := d.engine.BoardFiles(d.ctx, r.Project)
		if err != nil {
			return err
		}
		look := nodes.CardLook{Project: r.ID, Issue: one.issue, Setup: board, Files: files}
		for _, column := range []string{"Open", "In Progress"} {
			look.Column, look.Moved = column, column == "In Progress"
			if _, err := d.engine.CardRead(d.ctx, look); err != nil {
				return err
			}
		}
		look.Moved = false
		if one.issue == "BOOK-12" {
			look.Column = "Open"
			_, err = d.engine.CardRead(d.ctx, look)
		} else {
			err = d.engine.CardUnread(d.ctx, look, "the program of the board is not found: tracker-mcp")
		}
		if err != nil {
			return err
		}
		if err := d.attempt(run.ID, nil, "Reading the project."); err != nil {
			return err
		}
	}
	return nil
}

// askedToReview are pull requests of colleagues, one for each turn a review may be at, and a channel that is not read
// any more.
func (d *demo) askedToReview(r repository) error {
	since := func(hours float64) time.Time {
		return time.Now().UTC().Add(-time.Duration(hours * float64(time.Hour)))
	}
	forge, channel := external.IncomingSource{Kind: external.SourceForge, Name: "example.invalid/bookshelf reader"}, external.IncomingSource{Kind: external.SourceChannel, Name: "T1 C1 U1"}
	for _, source := range []external.IncomingSource{forge, channel} {
		if err := d.engine.IncomingRead(d.ctx, r.ID, source); err != nil {
			return err
		}
	}
	for _, in := range []external.Incoming{
		{Number: 41, Title: "Show how many copies are left", Author: "ada", State: external.New, Since: since(2)},
		{Number: 38, Title: "Sort the search by the year of the first edition, not of the last one", Author: "bo", State: external.FollowUp, Since: since(27), Reviewed: since(50)},
		{Number: 42, Title: "Send the receipt again", Author: "cy", State: external.New, Since: since(.5), Mention: &external.Mention{At: since(.5)}},
		{Number: 35, Title: "Keep a wish list", Author: "ada", State: external.Author, Since: since(75), Reviewed: since(75)},
		{Number: 40, Title: "Print the labels in batches", Author: "bo", Unread: "the forge does not show whether anything was pushed after the review", Reviewed: since(20)},
		{Number: 29, Title: "Round the prices once", Author: "cy", State: external.New, Since: since(100)},
		{Number: 29, Title: "Round the prices once", Author: "cy", State: external.Done, Reviewed: since(80)},
	} {
		in.Pull, in.As = fmt.Sprintf("https://example.invalid/bookshelf/pull/%d", in.Number), "reader"
		if err := d.engine.RecordIncoming(d.ctx, r.ID, in); err != nil {
			return err
		}
	}
	channel.Why = "Slack does not take the token any more; save another one on the page This Mac"
	return d.engine.IncomingUnread(d.ctx, r.ID, channel)
}

// messages are three requests to the team's channel: one was sent and answered, one waits for the person's yes, and
// of one nobody knows whether it arrived.
func (d *demo) messages(projects ...repository) error {
	place := external.ChannelPlace{
		ChannelPerson: external.ChannelPerson{Workspace: "T0DEMO", Team: "Paper Moon", Person: "U0DEMO", As: "Ada Reader"},
		Channel:       "C0DEMO", Name: "books-dev", Link: "https://example.invalid/archives/C0DEMO",
	}
	for _, r := range projects {
		due, err := d.engine.MessagesDue(d.ctx, r.ID)
		if err != nil {
			return err
		}
		for _, one := range due {
			task, run := one.Run.Task, one.Run.ID
			if task != "add-currency" && task != "night-theme" && task != "large-print" {
				continue
			}
			at := place
			at.Shared = task == "night-theme"
			text := "Please review: " + d.engine.MessageTitle(r.Project, task) + "\n" + one.Pull
			if err := d.engine.AskMessage(d.ctx, one, at, text); err != nil {
				return err
			}
			if task == "night-theme" {
				continue
			}
			var asked nodes.PullTalk
			if err := d.store.Read(d.ctx, func(tx nodes.Tx) (err error) { asked, _, err = nodes.TalkOfRun(tx, one.Run); return err }); err != nil {
				return err
			}
			now := time.Now().UTC()
			m, err := d.engine.BeginMessage(d.ctx, run, asked.Open().Seq, text, now)
			if err != nil {
				return err
			}
			end := external.MessageEnd{State: external.MessageSent, ID: "1.000001", Link: at.Link + "/p1000001"}
			if task == "large-print" {
				end = external.MessageEnd{State: external.MessageUnknown, Why: "Slack did not answer in time"}
			}
			if err := d.engine.EndMessage(d.ctx, run, m, end, false); err != nil {
				return err
			}
			if task == "large-print" {
				err = d.engine.EndMessage(d.ctx, run, m, end, true)
			} else {
				_, err = d.engine.HearTeam(d.ctx, run, external.Heard{Reactions: []external.Reaction{{Name: "eyes", Count: 2}, {Name: "tada", Count: 1}}, Replies: 3, Last: now})
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// sentOutside carries a run of a new task as far as its pull request.
func (d *demo) sentOutside(r repository, task, title string) (string, error) {
	if err := d.engine.SetReach(d.ctx, r.ID, reach.PullRequest); err != nil {
		return "", err
	}
	run, err := d.auto(r, nodes.Stops, task, title)
	if err != nil {
		return "", err
	}
	if err := d.stages(run.ID, d.rest()...); err != nil {
		return "", err
	}
	if err := d.pause(); err != nil {
		return "", err
	}
	return run.ID, d.engine.SetReach(d.ctx, r.ID, reach.Default)
}

// talked records a conversation about the latest step of a stage of a run, as the daemon does when
// an agent is talked with: its start, what it cost and how it ended. The demo starts no agent.
func (d *demo) talked(run, stage string, how nodes.TalkEnd, draft string) error {
	var node string
	if err := d.store.Read(d.ctx, func(tx nodes.Tx) error {
		made, err := tx.Nodes(run)
		for _, n := range made {
			if n.Stage == stage {
				node = n.ID
			}
		}
		if err == nil && node == "" {
			err = nodes.ErrNotFound
		}
		return err
	}); err != nil {
		return fmt.Errorf("the %s of the run: %w", stage, err)
	}
	if err := d.pause(); err != nil {
		return err
	}
	name := "demo-" + run
	if err := d.engine.TalkStarted(d.ctx, run, node, name); err != nil {
		return err
	}
	if err := d.engine.TalkCost(d.ctx, run, node, name, 0.02, true); err != nil {
		return err
	}
	return d.engine.TalkEnded(d.ctx, run, name, how, []byte(draft))
}

// runOf is the run of a task that a scene before has started.
func (d *demo) runOf(task string) (id string, err error) {
	err = d.store.Read(d.ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{})
		for _, r := range runs {
			if r.Task == task {
				id = r.ID
			}
		}
		if err == nil && id == "" {
			err = nodes.ErrNotFound
		}
		return err
	})
	return id, err
}

// agreedAtGate leaves a text at the gate of the search, which goes into the remark.
func (d *demo) agreedAtGate() error {
	run, err := d.runOf("search-orders")
	if err != nil {
		return err
	}
	return d.talked(run, "design", nodes.TalkDrafted, "Support notes are searched too, but only for managers.\n\n"+
		"- Keep the table of its own; add a column for notes.\n"+
		"- Reading it asks for the role manager; others get matches without notes.\n"+
		"- Say in the design what happens to a note when it is deleted.")
}

// agreedWhileRunning leaves a text about the stage that still renames the cart.
func (d *demo) agreedWhileRunning() error {
	run, err := d.runOf("rename-cart")
	if err != nil {
		return err
	}
	return d.talked(run, "implement", nodes.TalkDrafted, "Leave the database as it is: no table and no column is renamed.\n\n"+
		"- Take back the rename of carts.id that was begun.\n"+
		"- Rename in code, texts and addresses only.")
}

// brokenOff is a talk about a finished stage that was cut off, so the next one does not begin.
func (d *demo) brokenOff(r repository) error {
	run, err := d.auto(r, nodes.Stops, "delivery-date", "Show the delivery date on an order")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, done(artifacts.Specification, specification), change()); err != nil {
		return err
	}
	return d.talked(run.ID, "implement", nodes.TalkBroke, "")
}
