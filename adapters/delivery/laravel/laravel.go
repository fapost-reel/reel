// Package laravel is the framework application of the interface: the pages, their actions and the
// live messages. The daemon puts its door in front of the handler Build returns.
package laravel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/broadcast"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/bootstrap"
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
	"github.com/fapost-reel/reel/adapters/delivery/laravel/live"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/routes"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/workspace"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// Scripts is what the pages ask of the projects' scripts; lead.Leader does.
type Scripts interface {
	settings.Scripts
	runs.Scripts
}

// Deps is what the application works with. It opens nothing of its own.
type Deps struct {
	Store   nodes.Store
	Engine  *nodes.Engine
	Content nodes.Content
	// Machine is what starts runs; nil leaves that out.
	Machine runs.Machine
	// NoRuns says why there is no Machine.
	NoRuns string
	// Issues reads an issue of a project's tracker; nil leaves that out.
	Issues tracker.Reader
	// Talk starts a conversation with an agent, about a new task or a step of a run, and Talks is what
	// the page of a run asks of those; nil leaves them out, for the reason NoRuns says.
	Talk  func(context.Context, terminal.What) (executors.Conversation, error)
	Talks runs.Talks
	// Conversations says which conversations of a project are kept and open; nil where none is held.
	Conversations conversations.Talks
	// Home is the person's home directory, for a path that begins with "~/".
	Home string
	// OS is what a fault report calls the system, such as "macOS 15"; "" is unknown.
	OS string
	// User is the name of the system's user, which a fault report is held against; "" is unknown.
	User string
	// Folders opens the window that chooses a project's folder; nil where there is none.
	Folders projects.Folders
	// Assets replaces the page embedded in the program.
	Assets fs.FS
	Log    *slog.Logger
	// What the settings pages ask of this computer; see settings.Handler. Each may be left out.
	Repository    settings.Repository
	Changes       settings.Changes
	NoChanges     string
	DefaultBranch func(ctx context.Context, root, account string) (string, error)
	// Words are those of the forge of a checkout's origin.
	Words    func(ctx context.Context, root string) forge.Words
	Tokens   settings.Tokens
	NoTokens string
	// Messages sends the messages to the person; without it NoRuns says why none is sent.
	Messages settings.Messages
	// Team sends the messages to a project's team; nil where none is sent.
	Team runs.Team
	// Places finds the containers projects live in; nil leaves that out, for the reason NoRuns says.
	Places settings.Places
	// HomeTools finds the tools of the home folder a person may allow; nil leaves that out, as Places.
	HomeTools settings.HomeTools
	// Scripts runs the projects' scripts; nil leaves them out, for the reason NoRuns says.
	Scripts Scripts
	// Boards reads the boards of the projects; nil leaves them out, for the reason NoRuns says.
	Boards settings.Boards
	// Programs and Missing are what "This Mac" says of the programs Reel uses; see settings.Handler.
	Programs workspace.Programs
	Missing  func() []string
	Data     string
	// Build, LastCopy and Backups are what "This Mac" says of Reel itself; see settings.Handler.
	Build    *buildinfo.Build
	LastCopy func() (settings.Copy, bool, error)
	Backups  string
	// Builds switches between builds of Reel; nil where there are none, see settings.Builds.
	Builds settings.Builds
	// Login starts Reel at login; nil leaves it out, as in next, see settings.Login.
	Login settings.Login
	// What the knowledge page asks of the leader; see knowledge.Handler. Each may be left out.
	Decisions   knowledge.Decisions
	NoDecisions string
	// What the specs page asks of the leader; see specs.Handler. It may be left out.
	Specs   specs.Reader
	NoSpecs string
	// What the release page asks of the leader; see release.Handler. It may be left out.
	Releases   release.Leader
	NoReleases string
	// Acts are the checks and locks the buttons share with an agent's tools; made here when the daemon
	// gives none.
	Acts *acts.Acts
	// Inner is told the port Reverb listens on inside, when it is chosen; nil for nobody.
	Inner func(port int)
	// Next says that this is the Reel of the line "next", which every page marks. NoMessages says why
	// it has no Messages where NoRuns does not, ChecksClosed and Stable are settings.Handler's.
	Next         bool
	NoMessages   string
	ChecksClosed string
	Stable       func(context.Context) settings.Stable
}

// buildsMeta has the page ask how the builds stand, which only a Reel started by a parent can say.
const buildsMeta = `<meta name="reel-builds" content="1">`

func tagged(tags func(string) (template.HTML, error), d Deps) func(string) (template.HTML, error) {
	var meta template.HTML
	if d.Builds != nil {
		meta = buildsMeta
	}
	if d.Next {
		commit := ""
		if d.Build != nil {
			commit = d.Build.Commit
		}
		meta += template.HTML(`<meta name="reel-line" content="next" data-commit="` + template.HTMLEscapeString(commit) + `">`)
	}
	if meta == "" {
		return tags
	}
	return func(entry string) (template.HTML, error) {
		out, err := tags(entry)
		return out + meta, err
	}
}

// sendWithin bounds one message to Reverb, so that a Reverb that hangs does not stop the follower.
const sendWithin = 2 * time.Second

// application is what Build made, with what the tests of this package look at.
type application struct {
	handler http.Handler
	inner   inner
	close   func() error
}

// Build makes the handler of the interface for an origin and starts Reverb and the follower of
// the journal. The function it returns stops them; they also end with the context.
func Build(ctx context.Context, d Deps, origin string) (http.Handler, func() error, error) {
	a, err := build(ctx, d, origin)
	if err != nil {
		return nil, nil, err
	}
	return a.handler, a.close, nil
}

// reelVersion is the version of the running build, as a fault report says it.
func reelVersion(d Deps) string {
	if d.Build != nil {
		return d.Build.Version()
	}
	return buildinfo.Version()
}

func build(ctx context.Context, d Deps, origin string) (*application, error) {
	if d.Store == nil || d.Engine == nil || d.Content == nil {
		return nil, errors.New("the interface needs a store, an engine and the contents")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	page, err := newAssets(d.Assets)
	if err != nil {
		return nil, err
	}
	in, port, err := newInner()
	if err != nil {
		return nil, err
	}
	if d.Inner != nil {
		d.Inner(port)
	}
	// It ends with the context Build was given and when the application is closed.
	ctx, cancel := context.WithCancel(ctx)
	terminals := &terminal.Terminals{Open: d.Talk, No: d.NoRuns, Stop: ctx, Log: d.Log,
		Known: func(ctx context.Context, project string) error {
			return d.Store.Read(ctx, func(tx nodes.Tx) error {
				_, err := tx.Project(project)
				return err
			})
		},
	}
	if d.Talks != nil {
		terminals.Can = func(ctx context.Context, project, run, node string) string {
			var r nodes.Run
			if err := d.Store.Read(ctx, func(tx nodes.Tx) (err error) {
				r, err = tx.Run(run)
				return err
			}); err != nil || r.Project != project {
				return "Reel does not know this run."
			}
			return d.Talks.CanDiscuss(ctx, run, node)
		}
	}
	var accounts func(context.Context, string) ([]string, forge.Words, error)
	var head func(context.Context, string) (string, error)
	if d.Machine != nil {
		accounts, head = d.Machine.Accounts, d.Machine.Head
	}
	if d.Acts == nil {
		d.Acts = acts.New(d.Engine, d.Machine, d.NoRuns)
	}
	waits := &waiting.Handler{Acts: d.Acts, Log: d.Log}
	noTalks := ""
	if d.Talk == nil {
		noTalks = d.NoRuns
	}
	if d.Talk != nil {
		terminals.Readable = func(ctx context.Context, path string) (string, error) {
			return d.Acts.Readable(ctx, d.Home, path)
		}
	}
	handlers := routes.Handlers{
		Terminals: terminals,
		Runs: &runs.Handler{Store: d.Store, Content: d.Content, Log: d.Log, Now: time.Now, Engine: d.Engine, Machine: d.Machine, NoRuns: d.NoRuns, Scripts: d.Scripts, Team: d.Team, Words: d.Words, Acts: d.Acts,
			Issues: d.Issues, Stop: ctx, Talks: d.Talks, Full: terminals.Full},
		Projects:      &projects.Handler{Store: d.Store, Engine: d.Engine, Acts: d.Acts, Home: d.Home, Folders: d.Folders, Now: time.Now, Stop: ctx, Log: d.Log},
		Connect:       &connect.Handler{Acts: d.Acts, Home: d.Home, NoAgents: noTalks, Words: d.Words, Boards: d.Boards, Log: d.Log},
		Autopilot:     &autopilot.Handler{Engine: d.Engine},
		Knowledge:     &knowledge.Handler{Store: d.Store, Decisions: d.Decisions, NoDecisions: d.NoDecisions, Now: time.Now, Log: d.Log},
		Specs:         &specs.Handler{Store: d.Store, Engine: d.Engine, Reader: d.Specs, NoReader: d.NoSpecs, Now: time.Now, Log: d.Log},
		Waiting:       waits,
		Flow:          &flow.Handler{Store: d.Store, Engine: d.Engine, Now: time.Now, Head: head, NoHead: d.NoRuns},
		Conversations: &conversations.Handler{Store: d.Store, Talks: d.Conversations, Lives: terminals, No: noTalks, Now: time.Now, Log: d.Log},
		Release:       &release.Handler{Store: d.Store, Leader: d.Releases, NoLeader: d.NoReleases, Acts: d.Acts, Now: time.Now, Log: d.Log},
		Queue:         &queue.Handler{Store: d.Store, Engine: d.Engine, Now: time.Now, Log: d.Log},
		Reviews:       &reviews.Handler{Store: d.Store, Engine: d.Engine, Now: time.Now, Log: d.Log},
		Report:        &report.Handler{Store: d.Store, Reel: reelVersion(d), OS: d.OS, Home: d.Home, User: d.User},
		Settings: &settings.Handler{Store: d.Store, Engine: d.Engine, Now: time.Now, Repository: d.Repository,
			Changes: d.Changes, NoChanges: d.NoChanges, Scripts: d.Scripts, NoScripts: d.NoRuns, Boards: d.Boards,
			Folder: func(ctx context.Context, path string) (string, error) { return d.Acts.Unlisted(ctx, d.Home, path) },
			Places: d.Places, HomeTools: d.HomeTools, NoPlaces: d.NoRuns, Home: d.Home,
			DefaultBranch: d.DefaultBranch, Words: d.Words, Tokens: d.Tokens, NoTokens: d.NoTokens, Messages: d.Messages, NoMessages: cmp.Or(d.NoMessages, d.NoRuns), Address: origin, Data: d.Data,
			Build: d.Build, LastCopy: d.LastCopy, Backups: d.Backups, Builds: d.Builds, Login: d.Login,
			Stable: d.Stable, ChecksClosed: d.ChecksClosed, Programs: d.Programs, Missing: d.Missing, Accounts: accounts},
	}
	app, err := laravel.New(bootstrap.Options(bootstrap.Settings{
		Origin: origin, ReverbPort: port, Log: d.Log,
		Vite: tagged(page.tags, d), Version: page.version,
		Reverb: in.guard(), Share: forgeWords(d), Web: handlers.Web, Channels: routes.Channels,
	}))
	if err != nil {
		cancel()
		return nil, err
	}

	var running sync.WaitGroup
	start := func(fn func()) {
		running.Add(1)
		go func() {
			defer running.Done()
			fn()
		}()
	}
	stop := sync.OnceValue(func() error {
		cancel()
		running.Wait()
		// A conversation leaves no process or copy behind the daemon.
		terminals.Wait()
		handlers.Runs.Close()
		return app.Close()
	})

	start(func() { supervise(ctx, d.Log, reverbPause, reverbStart(app)) })
	if err := in.ready(ctx); err != nil {
		return nil, errors.Join(err, stop())
	}

	follower := &live.Follower{
		Store: d.Store, Log: d.Log,
		Send: func(ctx context.Context, m live.Message) error {
			ctx, cancel := context.WithTimeout(app.Context(ctx), sendWithin)
			defer cancel()
			if err := broadcast.SendNow(ctx, broadcast.Private(routes.Channel(m.Project)), live.Name, m); err != nil {
				return err
			}
			return broadcast.SendNow(ctx, broadcast.Private(routes.Everything), live.Name, m)
		},
	}
	// The place in the journal is taken before the first page can be, so that no event falls
	// between them. Taking it later would leave a gap nobody is told of, and a database that was
	// just opened and cannot be read is no passing fault: no page is served then.
	if err := follower.Poll(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("the journal cannot be followed: %w", err), stop())
	}
	start(func() { follower.Run(ctx) })

	mux := http.NewServeMux()
	mux.Handle("GET /app/{key}", in.proxy(d.Log))
	// Beside the framework's router: there a request has 30 s and the answer a wrapper.
	mux.Handle("GET /terminals/{id}", terminals)
	mux.Handle("GET /build/", page.handler())
	mux.Handle("/", app)
	return &application{handler: mux, inner: in, close: stop}, nil
}
