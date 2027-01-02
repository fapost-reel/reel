// Package routes says which address leads where.
package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/autopilot"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/connect"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/conversations"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/flow"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/knowledge"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/projects"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/queue"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/release"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/report"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/reviews"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/specs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/waiting"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
)

// Handlers answer the requests of the page.
type Handlers struct {
	Runs      *runs.Handler
	Autopilot *autopilot.Handler
	Knowledge *knowledge.Handler
	Queue     *queue.Handler
	Reviews   *reviews.Handler
	Report    *report.Handler
	Projects  *projects.Handler
	Settings  *settings.Handler
	Specs     *specs.Handler
	Release   *release.Handler
	Waiting   *waiting.Handler
	Terminals *terminal.Terminals
	// Conversations is the page of a project's conversations.
	Conversations *conversations.Handler
	// Flow is the page of the models of a project's stages.
	Flow *flow.Handler
	// Connect is the page that connects a folder.
	Connect *connect.Handler
}

// Web are the pages and their actions.
func (h Handlers) Web(r *routing.Router, _ *config.Config) {
	r.Get("/", h.Projects.Show)
	r.Get("/connect", h.Connect.Show)
	// They start git or ask the forge, each within a limit of its own.
	r.Get("/connect/rows", h.Connect.Rows).Timeout(0)
	r.Get("/connect/look", h.Connect.Look).Timeout(0)
	r.Post("/connect/look", h.Connect.LookWith).Timeout(0)
	r.Get("/connect/limits", h.Connect.Limits).Timeout(0)
	r.Get("/connect/request", h.Connect.Request).Timeout(0)
	r.Post("/connect", h.Connect.Connect).Timeout(0)
	r.Post("/connect/send", h.Connect.Send).Timeout(0)
	r.Post("/connect/take-back", h.Connect.TakeBack).Timeout(0)
	r.Post("/connect/forget", h.Connect.Forget)
	r.Post("/connect/read", h.Terminals.Reading)
	// Only a person on the page answers whether a project is trusted.
	r.Post("/trust", h.Connect.Trust)
	// The steps of a board's setup, of the folder the query names. Its section goes with the connection.
	h.setup(r, "/connect/board")
	r.Get("/projects/{project}", h.Runs.Show)
	r.Get("/projects/{project}/runs/{run}", h.Runs.Show)
	r.Get("/projects/{project}/requests/{event}", h.Runs.Request)
	r.Get("/projects/{project}/waiting", h.Waiting.Moved)
	r.Get("/projects/{project}/waiting/proposals/{proposal}/standing", h.Waiting.Standing).Timeout(0)
	r.Post("/projects/{project}/proposals/{proposal}/take", h.Waiting.Take)
	r.Post("/projects/{project}/proposals/{proposal}/decline", h.Waiting.Decline)
	r.Get("/projects/{project}/conversations", h.Conversations.Show)
	r.Get("/projects/{project}/flow", h.Flow.Show)
	r.Post("/projects/{project}/flow/model", h.Flow.Model)
	r.Post("/projects/{project}/flow/reset", h.Flow.Reset)
	r.Get("/projects/{project}/queue", h.Queue.Show)
	r.Post("/projects/{project}/queue/change", h.Queue.Change)
	r.Post("/projects/{project}/queue/prune", h.Queue.Prune)
	r.Get("/projects/{project}/reviews", h.Reviews.Show)
	r.Get("/projects/{project}/release", h.Release.Show)
	// The forge is asked; the handler has its own limit.
	r.Get("/projects/{project}/release/read", h.Release.Read).Timeout(0)
	r.Post("/projects/{project}/release/plan", h.Release.Plan)
	r.Post("/projects/{project}/release/wait", h.Release.Wait)
	r.Post("/projects/{project}/release/drop", h.Release.Drop)
	// These read the branch, make a tree or read files, within the handler's own limit.
	r.Post("/projects/{project}/release/prepare", h.Release.Prepare).Timeout(0)
	r.Post("/projects/{project}/release/add", h.Release.Add).Timeout(0)
	r.Get("/projects/{project}/release/rules", h.Release.Rules).Timeout(0)
	r.Post("/projects/{project}/release/correct", h.Release.Correct).Timeout(0)
	r.Get("/projects/{project}/release/start", h.Release.Start).Timeout(0)
	// The draft of a fault report and the check of the person's edit: nothing is sent, kept or logged.
	r.Get("/report", h.Report.Show)
	r.Post("/report/check", h.Report.Check)
	r.Get("/projects/{project}/report", h.Report.Show)
	r.Post("/projects/{project}/report/check", h.Report.Check)
	r.Get("/projects/{project}/specs", h.Specs.Show)
	// As for knowledge: the handler has its own limit.
	r.Get("/projects/{project}/specs/documents", h.Specs.Documents).Timeout(0)
	r.Post("/projects/{project}/specs/send", h.Specs.Send).Timeout(0)
	r.Get("/projects/{project}/knowledge", h.Knowledge.Show)
	// A forge that hangs is waited for longer than the framework's 30 s; the handler has its own limit.
	r.Get("/projects/{project}/knowledge/documents", h.Knowledge.Documents).Timeout(0)
	r.Post("/projects/{project}/knowledge/decisions", h.Knowledge.Send).Timeout(0)
	r.Post("/projects/{project}/autopilot", h.Autopilot.Set)
	r.Post("/projects/{project}/autopilot/resume", h.Autopilot.Resume)
	r.Post("/projects", h.Projects.Add)
	r.Post("/projects/{project}/disconnect", h.Projects.Disconnect)
	// It answers when the person has chosen, and the window has a limit of its own.
	r.Post("/projects/folder", h.Projects.Choose).Timeout(0)
	r.Get("/projects/{project}/tasks", h.Runs.Tasks)
	r.Get("/projects/{project}/starts", h.Runs.Starts).Timeout(0)
	r.Get("/projects/{project}/accounts", h.Runs.Accounts)
	r.Get("/projects/{project}/tasks/new", h.Runs.New)
	r.Post("/projects/{project}/tasks", h.Runs.Create).Timeout(0)
	r.Post("/projects/{project}/tasks/dialog", h.Terminals.Dialog)
	r.Post("/projects/{project}/conversations/talk", h.Terminals.Conversation)
	r.Post("/projects/{project}/conversations/{name}/end", h.Terminals.End).Timeout(0)
	// The one body a terminal takes beside what is typed: an image, and no larger one is read.
	r.Post("/terminal/{name}/paste", h.Terminals.Paste).Limits(web.Limits{Body: executors.PasteLimit})
	r.Post("/projects/{project}/account", h.Runs.SetAccount)
	r.Post("/projects/{project}/tracker", h.Runs.AllowTracker)
	// The reading has a limit of its own, and the framework's 30 s would cut it.
	r.Post("/projects/{project}/tasks/issue", h.Runs.ReadIssue).Timeout(0)
	r.Post("/projects/{project}/tasks/{task}/issue", h.Runs.IssueNow).Timeout(0)
	r.Post("/projects/{project}/runs", h.Runs.Start).Timeout(0)
	r.Post("/projects/{project}/reach", h.Autopilot.Level)
	r.Get("/projects/{project}/runs/{run}/preview", h.Runs.Preview)
	// Git and the forge are asked; the look has a limit of its own, over the framework's 30 s.
	r.Get("/projects/{project}/runs/{run}/outcome", h.Runs.Outcome).Timeout(0)
	r.Get("/projects/{project}/runs/{run}/changes", h.Runs.Changes).Timeout(0)
	r.Post("/projects/{project}/runs/{run}/send", h.Runs.Send)
	// The preview is made again, as it is asked for above.
	r.Post("/projects/{project}/runs/{run}/wording", h.Runs.Wording)
	// The documents are put back with git; it has a limit of its own.
	r.Post("/projects/{project}/runs/{run}/leave-out", h.Runs.LeaveOut).Timeout(0)
	r.Post("/projects/{project}/runs/{run}/send-back", h.Runs.SendBack)
	// Run fetches the default branch first.
	r.Post("/projects/{project}/runs/{run}/scripts/run", h.Runs.RunScript).Timeout(0)
	r.Post("/projects/{project}/runs/{run}/scripts/leave", h.Runs.LeaveScript)
	r.Post("/projects/{project}/runs/{run}/scripts/stop", h.Runs.StopScript)
	r.Post("/projects/{project}/runs/{run}/merge", h.Runs.Merge)
	r.Post("/projects/{project}/runs/{run}/check-again", h.Runs.CheckAgain)
	r.Post("/projects/{project}/runs/{run}/answer", h.Runs.Answer)
	r.Post("/projects/{project}/runs/{run}/class", h.Runs.Class)
	r.Post("/projects/{project}/runs/{run}/repeat", h.Runs.Repeat)
	r.Post("/projects/{project}/runs/{run}/rework", h.Runs.Rework)
	r.Post("/projects/{project}/runs/{run}/dismiss", h.Runs.Dismiss)
	r.Post("/projects/{project}/runs/{run}/defect", h.Runs.MarkDefect)
	r.Post("/projects/{project}/runs/{run}/defect/back", h.Runs.TakeDefectBack)
	r.Post("/projects/{project}/runs/{run}/waive", h.Runs.Waive)
	r.Post("/projects/{project}/runs/{run}/criterion", h.Runs.Criterion)
	// The default branch is fetched and a tree is made from it.
	r.Post("/projects/{project}/runs/{run}/fresh", h.Runs.Fresh).Timeout(0)
	r.Post("/projects/{project}/runs/{run}/talk", h.Terminals.Talk)
	// The agent is stopped and its processes proved gone before the answer.
	r.Post("/projects/{project}/runs/{run}/talk/end", h.Runs.EndTalk).Timeout(0)
	r.Post("/projects/{project}/runs/{run}/talk/confirm", h.Runs.ConfirmTalk)
	r.Post("/projects/{project}/runs/{run}/talk/drop", h.Runs.DropTalk)
	r.Post("/projects/{project}/runs/{run}/talk/leave", h.Runs.LeaveTalk)
	r.Post("/projects/{project}/runs/{run}/approve", h.Runs.Approve)
	r.Post("/projects/{project}/runs/{run}/design-answer", h.Runs.DesignAnswer)
	r.Post("/projects/{project}/runs/{run}/cancel", h.Runs.Cancel)
	r.Post("/projects/{project}/runs/{run}/pause", h.Runs.Pause)
	r.Post("/projects/{project}/runs/{run}/resume", h.Runs.Resume)
	r.Post("/projects/{project}/runs/{run}/stop", h.Runs.StopStage)
	r.Post("/projects/{project}/runs/{run}/hold-merge", h.Runs.HoldMerge)
	r.Post("/projects/{project}/runs/{run}/end-external", h.Runs.EndExternal)
	r.Post("/projects/{project}/runs/{run}/card", h.Runs.AnswerCard)
	// Slack is asked up to three times, each within a limit of its own.
	r.Post("/projects/{project}/runs/{run}/message", h.Runs.Message).Timeout(0)
	r.Get("/projects/{project}/machine", h.Settings.Machine)
	r.Get("/projects/{project}/settings", h.Settings.Show)
	r.Get("/projects/{project}/settings/base", h.Settings.Base)
	// It fetches the default branch and may ask the forge for a CI, within a limit of its own.
	r.Get("/projects/{project}/settings/team/preview", h.Settings.Preview).Timeout(0)
	r.Post("/projects/{project}/settings/team", h.Settings.Send)
	r.Post("/projects/{project}/settings/parallel", h.Settings.Parallel)
	r.Post("/projects/{project}/settings/checks_wait", h.Settings.ChecksWait)
	r.Post("/projects/{project}/settings/route_depth", h.Settings.Depth)
	r.Post("/projects/{project}/settings/check_access", h.Settings.Access)
	r.Post("/projects/{project}/settings/conversations", h.Settings.Conversations)
	// Both ask Docker, a call of which alone may take 10 s.
	r.Get("/projects/{project}/settings/place", h.Settings.Place).Timeout(0)
	r.Post("/projects/{project}/settings/place/allow", h.Settings.AllowPlace).Timeout(0)
	r.Post("/projects/{project}/settings/place", h.Settings.SetPlace)
	r.Post("/projects/{project}/settings/place/looked", h.Settings.Looked)
	// These and the two of the board ask the forge for the default branch, which may take longer than the
	// framework's 30 s.
	r.Get("/projects/{project}/settings/scripts", h.Settings.ReadScripts).Timeout(0)
	r.Post("/projects/{project}/settings/scripts/allow", h.Settings.AllowScripts).Timeout(0)
	r.Post("/projects/{project}/settings/scripts/off", h.Settings.ScriptsOff)
	r.Get("/projects/{project}/settings/board", h.Settings.ReadBoard).Timeout(0)
	r.Post("/projects/{project}/settings/board/allow", h.Settings.AllowBoard).Timeout(0)
	r.Post("/projects/{project}/settings/board/off", h.Settings.BoardOff)
	// These ask the tracker and the Keychain too.
	r.Get("/projects/{project}/settings/board/token", h.Settings.AskTracker).Timeout(0)
	r.Post("/projects/{project}/settings/board/token", h.Settings.SaveTracker).Timeout(0)
	h.setup(r, "/projects/{project}/settings/board/setup")
	r.Post("/projects/{project}/settings/board/setup", h.Settings.SendBoard).Timeout(0)
	r.Get("/projects/{project}/settings/home_tools", h.Settings.ReadHomeTools)
	r.Post("/projects/{project}/settings/home_tools", h.Settings.ChooseHomeTool)
	r.Get("/reel", h.Settings.Reel)
	r.Post("/reel/switch", h.Settings.SwitchBuild)
	r.Post("/reel/releases", h.Settings.FollowReleases)
	r.Post("/reel/back", h.Settings.BackBuild)
	r.Post("/reel/cancel", h.Settings.CancelSwitch)
	r.Post("/reel/dismiss", h.Settings.DismissFailed)
	r.Post("/reel/login", h.Settings.SetLogin)
	r.Post("/machine/parallel", h.Settings.MachineParallel)
	r.Post("/machine/spoken-language", h.Settings.SpokenLanguage)
	r.Post("/machine/documents-language", h.Settings.DocumentsLanguage)
	r.Post("/machine/notices", h.Settings.Notify)
	r.Post("/machine/telegram/token", h.Settings.SaveToken)
	r.Post("/machine/telegram/remove", h.Settings.RemoveToken)
	r.Post("/machine/telegram/chats", h.Settings.Chats)
	r.Post("/machine/telegram/chat", h.Settings.Chat)
	r.Post("/machine/telegram/test", h.Settings.TestTelegram)
	r.Post("/machine/slack/token", h.Settings.SaveSlack)
	r.Post("/machine/slack/remove", h.Settings.RemoveSlack)
	// It waits for a token that is being saved.
	r.Post("/machine/trackers/remove", h.Settings.RemoveTracker).Timeout(0)
	// The program that shows the notification has a limit of its own, at the framework's 30 s.
	r.Post("/machine/mac/test", h.Settings.TestDesktop).Timeout(0)
}

// Channel is the private channel of a project.
func Channel(project string) string { return "projects." + project }

// Everything is the private channel that hears of every project, also of one added later.
const Everything = "projects"

// Channels lets the page listen. Who reaches the application has passed the daemon's door, and
// the person there may see every project.
func Channels(c *routing.Channels) {
	open := func(*web.Request) (bool, error) { return true, nil }
	c.PrivateRequest(Channel("{project}"), open)
	c.PrivateRequest(Everything, open)
}

// setup are the steps that make the section of a board. They ask the forge, and the tracker up to five times, each within
// a limit of its own.
func (h Handlers) setup(r *routing.Router, at string) {
	r.Get(at, h.Settings.StartBoard).Timeout(0)
	r.Post(at+"/token", h.Settings.SaveSetupTracker).Timeout(0)
	r.Get(at+"/account", h.Settings.BoardAccount).Timeout(0)
	r.Get(at+"/places", h.Settings.BoardPlaces).Timeout(0)
	r.Get(at+"/fields", h.Settings.BoardFields).Timeout(0)
	r.Get(at+"/numbers", h.Settings.NumbersFit)
	r.Post(at+"/create", h.Settings.CreatePlace).Timeout(0)
	r.Post(at+"/settle", h.Settings.SettlePlace).Timeout(0)
	r.Post(at+"/try", h.Settings.TryBoard).Timeout(0)
	r.Post(at+"/preview", h.Settings.PreviewBoard).Timeout(0)
}
