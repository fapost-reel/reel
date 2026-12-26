package settings

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/forge"
)

// reelPrograms are the programs Reel uses, in the order "This Mac" lists them.
var reelPrograms = []string{"git", "gh", "glab", "claude"}

// forgePrograms are those Reel reaches a forge with, by the name the forge calls itself.
var forgePrograms = map[string]string{"GitHub": "gh", "GitLab": "glab"}

// programsWithin bounds all the answers about the programs together, so that they come within the
// 30 s the framework gives a request. A question of a version waits for the one before it and then
// for its sandbox, and one of an account may wait for a server.
const programsWithin = 15 * time.Second

// What is told of the account a forge's program is signed in to. Nothing of a login, a server or a
// failure goes to the page.
const (
	signedIn  = "yes"
	signedOut = "no"
	notKnown  = "unknown"
)

// worse says which of two such words stands for a service with several servers.
var worse = map[string]int{signedIn: 1, notKnown: 2, signedOut: 3}

// program is a row of the list: whether Reel's own PATH has it.
type program struct {
	Name  string `json:"name"`
	Found bool   `json:"found"`
}

// programAnswer is what takes longer to tell of a program.
type programAnswer struct {
	// Version is what the program says of itself as a stage finds it, "" where it did not say.
	Version string `json:"version"`
	// Account is "", "yes", "no" or "unknown", and Project the name of the project it is about.
	Account string `json:"account"`
	Project string `json:"project"`
}

func (h *Handler) programs() []program {
	missing := h.Missing()
	var out []program
	for _, name := range reelPrograms {
		out = append(out, program{Name: name, Found: !slices.Contains(missing, name)})
	}
	return out
}

// answers asks for the versions and, of the forge of each project, for its accounts, all at the same
// time. What has not come within the limit is left as not told. It returns no error: an error would
// fail the whole request and carry its words to the page.
func (h *Handler) answers(ctx context.Context, projects []frame.Project) map[string]programAnswer {
	ctx, cancel := context.WithTimeout(ctx, programsWithin)
	defer cancel()
	missing := h.Missing()
	out := map[string]programAnswer{}
	type told struct{ name, version string }
	versions := make(chan told, len(reelPrograms))
	asked := 0
	for _, name := range reelPrograms {
		out[name] = programAnswer{}
		if slices.Contains(missing, name) {
			continue
		}
		asked++
		go func() {
			said, found, err := h.Programs.ProgramVersion(ctx, name, nil)
			if err != nil || !found {
				said = ""
			}
			versions <- told{name, version(said)}
		}()
	}
	keep := func(t told) {
		a := out[t.name]
		a.Version = t.version
		out[t.name] = a
	}
	accounts := h.accounts(ctx, projects, missing)
	for range asked {
		select {
		case t := <-versions:
			keep(t)
		case <-ctx.Done():
			// What had come by then is told.
			select {
			case t := <-versions:
				keep(t)
			default:
			}
		}
	}
	for name, a := range accounts() {
		a.Version = out[name].Version
		out[name] = a
	}
	return out
}

// accounts begins to ask who is signed in to the forge of each project, once for each forge's words,
// which name its server. The function it returns waits for the answers.
func (h *Handler) accounts(ctx context.Context, projects []frame.Project, missing []string) func() map[string]programAnswer {
	type server struct {
		program, project string
		state            chan string
	}
	var servers []server
	seen := map[forge.Words]bool{}
	// Side by side: a git that hangs in one project then costs the others no more than its own limit.
	spoken := make([]forge.Words, len(projects))
	var asking sync.WaitGroup
	for i, p := range projects {
		if h.Words != nil {
			asking.Go(func() { spoken[i] = frame.Words(ctx, h.Words, p.Path) })
		}
	}
	asking.Wait()
	for i, p := range projects {
		words := spoken[i]
		name, ok := forgePrograms[words.Service]
		if !ok || seen[words] {
			continue
		}
		seen[words] = true
		s := server{program: name, project: p.Name, state: make(chan string, 1)}
		switch {
		case h.Accounts == nil || slices.Contains(missing, name):
			s.state <- ""
		default:
			go func() { s.state <- h.account(ctx, p.Path) }()
		}
		servers = append(servers, s)
	}
	return func() map[string]programAnswer {
		out := map[string]programAnswer{}
		for _, s := range servers {
			var state string
			select {
			case state = <-s.state:
			case <-ctx.Done():
				state = notKnown
			}
			if a, ok := out[s.program]; !ok || worse[state] > worse[a.Account] {
				out[s.program] = programAnswer{Account: state, Project: s.project}
			}
		}
		return out
	}
}

func (h *Handler) account(ctx context.Context, root string) string {
	logins, _, err := h.Accounts(ctx, root)
	switch {
	case errors.Is(err, forge.ErrAccount) || err == nil && len(logins) == 0:
		return signedOut
	case err != nil:
		return notKnown
	}
	return signedIn
}

var versionNumber = regexp.MustCompile(`\d+\.\d+\.\d+`)

// version is the number in what a program said, or all of it where there is none.
func version(said string) string { return cmp.Or(versionNumber.FindString(said), said) }
