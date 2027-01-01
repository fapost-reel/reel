package runs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/tracker"
)

// trackerProp is what the page shows of the project's tracker.File. State is "none" (no file or no
// pattern), "invalid", "off" (this Reel reads no tracker), "consent" or "ready".
type trackerProp struct {
	State   string   `json:"state"`
	Why     string   `json:"why"`
	Command []string `json:"command"`
	Tools   []string `json:"tools"`
	Hosts   []string `json:"hosts"`
	Reads   []string `json:"reads"`
	Digest  string   `json:"digest"`
	Pattern string   `json:"pattern"`
}

// reading is the project's tracker as the checkout's commit and the person's consent have it.
type reading struct {
	trackerProp
	config  tracker.Config
	pattern jigformat.IssuePattern
	commit  string
}

func (h *Handler) trackerOf(ctx context.Context, project nodes.Project) (out reading) {
	out.Command, out.Tools, out.Hosts, out.Reads = []string{}, []string{}, []string{}, []string{}
	end := func(state, why string) reading {
		out.State, out.Why = state, why
		return out
	}
	// A project without a tracker works as before, so what cannot be read ends here, not the page.
	failed := func(why string, err error) reading {
		h.Log.Warn("a tracker cannot be looked at", "project", project.ID, "why", why, "error", err)
		return end("invalid", why)
	}
	if h.Issues == nil || h.Machine == nil {
		return end("off", h.noMachine())
	}
	commit, err := h.Machine.Head(ctx, project.Path)
	if err != nil {
		return failed("The checkout has no commit that can be read.", err)
	}
	config, found, err := h.Engine.Source.Tracker(ctx, project.Path, commit)
	switch {
	case errors.Is(err, tracker.ErrInvalid):
		return end("invalid", said(err))
	case err != nil:
		return failed(tracker.File+" cannot be read from the checkout's commit.", err)
	}
	pattern, err := h.Engine.Tasks.IssuePattern(project.Path)
	if err != nil {
		return end("invalid", said(err))
	}
	var lacking []string
	if !found {
		lacking = append(lacking, "no "+tracker.File+" in the checkout's commit")
	}
	if pattern.IsZero() {
		lacking = append(lacking, "no task.issue_pattern in .ai/config.yaml")
	}
	if len(lacking) > 0 {
		return end("none", "This project has "+strings.Join(lacking, " and ")+".")
	}
	out.config, out.pattern, out.commit = config, pattern, commit
	out.Command, out.Tools = append(out.Command, config.Command...), append(out.Tools, config.Tools...)
	out.Hosts, out.Reads = append(out.Hosts, config.Hosts...), append(out.Reads, config.Reads...)
	out.Digest, out.Pattern = config.Digest(), pattern.String()
	if project.TrackerConsent != out.Digest {
		return end("consent", "")
	}
	return end("ready", "")
}

func (h *Handler) projectOf(ctx context.Context, id string) (p nodes.Project, all []nodes.Project, err error) {
	err = h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(id); err == nil {
			all, err = tx.Projects()
		}
		return err
	})
	return p, all, err
}

// AllowTracker keeps a person's yes to what the page showed, and to nothing else.
func (h *Handler) AllowTracker(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Digest string `json:"digest"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	project, _, err := h.projectOf(r, r.PathValue("project"))
	if err != nil {
		return frame.Fail(err)
	}
	now := h.trackerOf(r, project)
	switch {
	case now.State != "consent" && now.State != "ready":
		return web.Invalid("action", frame.Short(now.Why))
	case form.Digest != now.Digest:
		return web.Invalid("action", tracker.File+" has changed, so it is shown anew. Read it, then allow it.")
	}
	if err := h.Engine.AllowTracker(r, project.ID, now.Digest); err != nil {
		return frame.Fail(err)
	}
	return web.Back()
}

// issueAnswer is what came of pressing Read issue. State is "found", "consent" or "refused". It goes
// as JSON: the card's text does not fit the session's cookie and does not belong there.
type issueAnswer struct {
	State   string   `json:"state"`
	Message string   `json:"message"`
	Number  string   `json:"number"`
	Title   string   `json:"title"`
	Goal    string   `json:"goal"`
	Notes   []string `json:"notes"`
	// Card names what was kept of the issue, "" when nothing was. The form sends it back.
	Card string `json:"card"`
}

const (
	busyMessage   = "An issue is being read already. Wait for it to end, then read this one."
	deniedMessage = "The agent asked for tools " + tracker.File + " does not name, and was refused."
)

// oneReading is what readOne gives: the issue, or why there is none.
type oneReading struct {
	// state is "" for an issue that was read, else "consent", "number" (the text names no issue) or
	// "refused". message says why, for "refused" alone.
	state, message string
	number         string
	pattern        string
	got            tracker.Reading
	// failed answers a request Reel could not carry out.
	failed *web.Response
}

// readOne reads the issue a text names, as a person asked: one reading at a time, under their yes to
// the tracker's file, and journalled before anything is spent.
func (h *Handler) readOne(r *web.Request, text string) (out oneReading) {
	refuse := func(message string) oneReading {
		out.state, out.message = "refused", message
		return out
	}
	// Before anything is written, so that a second press leaves no trace. Close holds it for good.
	if !h.reading.TryLock() {
		return refuse(busyMessage)
	}
	defer h.reading.Unlock()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if h.Stop != nil {
		defer context.AfterFunc(h.Stop, cancel)()
		if h.Stop.Err() != nil {
			return refuse("Reel is stopping. Read the issue once it runs again.")
		}
	}
	project, all, err := h.projectOf(ctx, r.PathValue("project"))
	if err != nil {
		out.failed = frame.Fail(err)
		return out
	}
	now := h.trackerOf(ctx, project)
	switch now.State {
	case "ready":
	case "consent":
		out.state = "consent"
		return out
	default:
		return refuse(now.Why)
	}
	number := now.pattern.In(text)
	if number == "" {
		out.state, out.pattern = "number", now.Pattern
		return out
	}
	out.number = number
	proc, err := h.Engine.Process(ctx, project.ID, now.commit)
	if err != nil {
		return refuse("The process of the project cannot be read: " + said(err))
	}
	// A task with no class has the route that judges it, and the issue is read by who judges.
	route, _ := proc.Route("", "")
	stage, at := route.Stage(process.Classify)
	if at < 0 {
		return refuse("The project's process has no classify stage, which names the agent that reads an issue. Add one.")
	}
	req := tracker.Request{Config: now.config, Number: number, Executor: stage.Executor}
	if link, err := url.Parse(strings.TrimSpace(text)); err == nil && link.Host != "" {
		req.Link = link.String()
	}
	for _, p := range all {
		req.Closed = append(req.Closed, p.Path)
	}

	// In the way of a stop until its end is written.
	ending := &nodes.Ending{}
	leave, err := h.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkIssue, Project: project.ID, What: number, Ending: ending})
	if err != nil {
		return refuse(frame.Said(err))
	}
	defer leave()
	id, err := h.Engine.ReadingStarted(ctx, project.ID, number)
	if err != nil {
		out.failed = frame.Fail(err)
		return out
	}
	// A no ends the agent's reading, and its end is still written.
	reads, end := context.WithCancel(ctx)
	defer end()
	ending.With(end)
	got, err := h.Issues.ReadIssue(reads, req)
	// The reader's only error is that it is busy: it started nothing and spent nothing.
	if err != nil {
		got = tracker.Reading{Outcome: tracker.Refused}
	}
	if ended := h.Engine.ReadingEnded(ctx, project.ID, id, got.Outcome, got.Usage); ended != nil {
		h.Log.Error("the end of a reading cannot be written", "project", project.ID, "issue", number, "error", ended)
	}
	h.Log.Info("an issue was read", "project", project.ID, "issue", number, "outcome", got.Outcome)
	out.got = got
	switch {
	case errors.Is(err, tracker.ErrBusy):
		return refuse(busyMessage)
	case err != nil:
		return refuse("The issue could not be read. Read it again.")
	case got.Outcome != tracker.Found:
		message := unread(got, number)
		if got.Denied {
			message += " " + deniedMessage
		}
		return refuse(message)
	}
	return out
}

// ReadIssue reads one issue into the form. It starts no run.
func (h *Handler) ReadIssue(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Issue string `json:"issue"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	answer := func(a issueAnswer) *web.Response {
		if a.Notes == nil {
			a.Notes = []string{}
		}
		return web.JSON(a)
	}
	refuse := func(message string) *web.Response {
		return answer(issueAnswer{State: "refused", Message: frame.Short(message)})
	}
	read := h.readOne(r, form.Issue)
	switch {
	case read.failed != nil:
		return read.failed
	case read.state == "consent":
		return answer(issueAnswer{State: "consent", Message: "Allow what " + tracker.File + " starts, then read the issue."})
	case read.state == "number":
		return refuse(fmt.Sprintf("That is not an issue of this project. Give its number, which looks like %s, or a link to it.", read.pattern))
	case read.state != "":
		return refuse(read.message)
	}
	got, number := read.got, read.number
	goal, notes := tracker.Draft(got.Issue)
	taken := 0
	for _, c := range got.Issue.Comments {
		if c.Restricted == tracker.Public || c.Restricted == tracker.Unknown {
			taken++
		}
	}
	first := fmt.Sprintf("Read %s with %d comments.", number, taken)
	if taken == 1 {
		first = "Read " + number + " with 1 comment."
	}
	notes = append([]string{first}, notes...)
	if got.Denied {
		notes = append(notes, deniedMessage)
	}
	card, lost := h.keepCard(r, got.Issue)
	if lost != "" {
		notes = append(notes, lost)
	}
	return answer(issueAnswer{State: "found", Number: number, Title: got.Issue.Title, Goal: goal, Notes: notes, Card: card})
}

// unread says what happened to a reading that gave no issue, and what to do. It holds no text of the
// server or of the CLI.
func unread(got tracker.Reading, number string) string {
	switch got.Outcome {
	case tracker.NotFound:
		return "The tracker has no issue " + number + ", or your login cannot see it. Check the number and read it again."
	case tracker.NoAccess:
		return "The tracker refused access to " + number + ". Check the rights of the login its server uses."
	case tracker.LoginNeeded:
		return "The tracker's server asks for a login. Sign in as the server asks, outside Reel, then read the issue again."
	case tracker.NoServer:
		return "The tracker's server did not start. Check command in " + tracker.File + "."
	case tracker.NoTool:
		return "The tracker's server has no tool called " + got.Tool + ". Correct tools in " + tracker.File + "."
	case tracker.NoAnswer:
		return "The tracker did not answer. Read the issue again."
	case tracker.TimedOut:
		return "The reading did not end in time and was stopped. Read the issue again."
	case tracker.TooLong:
		return number + " is too long to be read. Fill the form yourself."
	case tracker.Malformed:
		return "The answer was not what Reel asks for. Read the issue again, or fill the form yourself."
	case tracker.Stopped:
		return "The reading was stopped. Read the issue again."
	}
	// Reel's own words: the existing refusals say what to do.
	if got.Failure.Message != "" {
		return said(errors.New(got.Failure.Message))
	}
	return "The issue could not be read. Read it again."
}
