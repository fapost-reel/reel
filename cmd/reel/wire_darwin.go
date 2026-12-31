package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/adapters/board/githubprojects"
	"github.com/fapost-reel/reel/adapters/board/gitlabboards"
	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/adapters/board/mcp"
	"github.com/fapost-reel/reel/adapters/board/youtrack"
	"github.com/fapost-reel/reel/adapters/channel/slack"
	"github.com/fapost-reel/reel/adapters/channel/telegram"
	"github.com/fapost-reel/reel/adapters/desktop/macos"
	forges "github.com/fapost-reel/reel/adapters/forge"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/adapters/hometools"
	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/secrets/keychain"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
)

// newMachine sets up what carries runs out, for the data directory at data. It returns why there is
// none, on a system that has none.
var newMachine = func(data string) (*machine, string) {
	if real, err := filepath.EvalSymlinks(data); err == nil {
		data = real
	}
	// macOS takes no relative path for a program.
	if abs, err := filepath.Abs(data); err == nil {
		data = abs
	}
	box := seatbelt.New()
	ports := &ownPorts{}
	containers := newDocker(data, box.StartDocker)
	// Whatever stops an attempt stops what it started in a container too.
	both := stopsBoth{Sandbox: box, containers: containers}
	cards := &mcp.Board{Sandbox: box, Data: data}
	claude := &claudecode.Runtime{Sandbox: both, Containers: containers, Secrets: keychain.Store{}, Data: data, OwnPorts: ports.list, HomeTools: hometools.Home{}}
	// Go's modules, so that a node can build and test without the network.
	if home, err := os.UserHomeDir(); err == nil {
		cards.Home = home
		modules := filepath.Join(home, "go", "pkg", "mod")
		if info, err := os.Lstat(modules); err == nil && info.IsDir() {
			claude.Read = []string{modules}
		}
		// The last tree of the public sums, which a newer toolchain is checked against. It is written
		// with the first one, so it is left out of an attempt while it is not there.
		claude.Read = append(claude.Read, filepath.Join(home, "go", "pkg", "sumdb", "sum.golang.org", "latest"))
	}
	gh, gl := &github.Forge{}, &gitlab.Forge{}
	// One client, so that a setup and the cards keep one distance and one rest.
	trackers := &httpapi.Board{Keys: keychain.Store{}, Programs: map[string]httpapi.Program{
		// GitHub has one server, so its address says nothing to gh.
		githubprojects.Program: {Token: func(ctx context.Context, _, account string) ([]byte, error) { return gh.BoardToken(ctx, account) }, Takes: githubprojects.Takes},
		gitlabboards.Program:   {Token: gl.BoardToken, Whose: gitlabboards.Whose, Takes: gitlabboards.Takes},
	}}
	return &machine{
		runtimes:   map[string]executors.Runtime{"claude-code": claude},
		sandbox:    both,
		containers: containers,
		scripts:    seatbelt.NewScripts(box),
		board:      cards,
		tracker:    trackers,
		boardSetup: []external.Connector{&youtrack.Connector{HTTP: trackers}, &githubprojects.Connector{HTTP: trackers}, &gitlabboards.Connector{HTTP: trackers}},
		homeTools:  hometools.Home{},
		ports:      ports,
		trees:      apfs.New(filepath.Join(data, "trees"), box),
		forge:      forges.Forges{GitHub: gh, GitLab: gl},
		secrets:    keychain.Store{},
		telegram:   telegram.Bot{},
		channel:    slack.Client{},
		desktop:    &macos.Notices{Dir: filepath.Join(data, "notices")},
		keeper:     keychain.Keeper{},
		issues:     claude,
	}, ""
}
