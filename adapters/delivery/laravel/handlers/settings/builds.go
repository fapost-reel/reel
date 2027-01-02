package settings

import (
	"context"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
)

// Builds switches between the builds of Reel. It is there where a parent started this one.
type Builds interface {
	// Switching is what the pages say of the builds now.
	Switching(ctx context.Context) Switching
	// Switch tries the build on a copy of the records and then switches to it: at once, or with wait
	// when nothing is under way. Back does the same for the previous one.
	Switch(ctx context.Context, commit string, wait bool) error
	Back(ctx context.Context, wait bool) error
	// MoveToMain does it for a build of main, and has this Mac follow main from then on; Releases ends that, and switches nothing.
	MoveToMain(ctx context.Context, commit string, wait bool) error
	Releases() error
	// Cancel gives up a switch that is not begun, Dismiss closes what is said of a failed one.
	Cancel() error
	Dismiss() error
}

// Switching is the state of the builds as a page shows it.
type Switching struct {
	// Managed is false where Reel was started by itself, with no builds to switch between.
	Managed bool `json:"managed"`
	// Phase is "", "trying", "waiting" or "stopping", and Target the commit it is about.
	Phase  string `json:"phase"`
	Target string `json:"target"`
	// Current is the build that runs.
	Current string `json:"current"`
	// Busy says that something is under way that a switch would cut off, and WaitsFor the runs a
	// waiting switch waits for.
	Busy     bool        `json:"busy"`
	WaitsFor []WaitedFor `json:"waitsFor"`
	// Problem is why the last press came to nothing, or why the builds cannot be read.
	Problem string `json:"problem"`
	// Offer is the release with the highest number past the current build, nil when there is none.
	Offer *OfferedBuild `json:"offer"`
	// Previous is nil where there is none to go back to.
	Previous *PreviousBuild `json:"previous"`
	// Failed is the build that did not start, until it is closed.
	Failed *FailedBuild `json:"failed"`
	// Versions are the release numbers of the builds that are releases, by commit; News is what the
	// release that runs says of itself.
	Versions map[string]string `json:"versions"`
	News     []Section         `json:"news"`
	// Unreleased is the newest build of main where it is past the current one and no release, so
	// that stable does not take it.
	Unreleased *UnreleasedBuild `json:"unreleased"`
	// OnMain says that this Mac follows main and a build of it runs: no release is offered then. Main is the newest build made to
	// follow the one that runs, nil when there is none.
	OnMain bool       `json:"onMain"`
	Main   *MainBuild `json:"main"`
	// GoBack is the command that brings back the release left for main, also when Reel does not come up.
	GoBack string `json:"goBack"`
	// Back is the command that goes back to the build before where there is no page to press on.
	Back string `json:"back"`
	// OldParent says that the parent is too old to go back by itself in every case where a newer one does.
	OldParent bool `json:"oldParent"`
}

type MainBuild struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
	// Missing names what keeps it from being switched to; Untested says that the tests of this Mac did not run on it.
	Missing  []string `json:"missing"`
	Untested bool     `json:"untested"`
	// Unfit is why Reel takes it no longer by itself, "" where it does.
	Unfit string `json:"unfit"`
}

// Section is what the change log says of one release.
type Section struct {
	Version string `json:"version"`
	Text    string `json:"text"`
}

type UnreleasedBuild struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
}

type WaitedFor struct {
	Project string `json:"project"`
	Run     string `json:"run"`
	Task    string `json:"task"`
}

type OfferedBuild struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
	// Missing names the checks that did not pass; with any there is no button.
	Missing []string `json:"missing"`
	// Version is its release number, and News what a switch to it brings.
	Version string    `json:"version"`
	News    []Section `json:"news"`
}

type PreviousBuild struct {
	Commit string `json:"commit"`
	// Why says why there is no going back, "" when there is.
	Why string `json:"why"`
}

type FailedBuild struct {
	Commit string    `json:"commit"`
	Why    string    `json:"why"`
	At     time.Time `json:"at"`
	// Fell says that Reel went back from it by itself, after it fell over or did not start twice.
	Fell bool `json:"fell"`
}

type told struct {
	// Message is why nothing was done, "" when it was.
	Message string `json:"message"`
}

func said(err error) *web.Response {
	if err != nil {
		return web.JSON(told{Message: frame.Said(err)})
	}
	return web.JSON(told{})
}

// Reel says how the builds stand, which every page asks.
func (h *Handler) Reel(r *web.Request) *web.Response {
	if h.Builds == nil {
		return web.JSON(Switching{})
	}
	return web.JSON(h.Builds.Switching(r))
}

func (h *Handler) SwitchBuild(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Commit string `json:"commit"`
		Wait   bool   `json:"wait"`
		// Main is the press that moves to a build of main, which is no release.
		Main bool `json:"main"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Builds == nil {
		return web.JSON(told{Message: notManaged})
	}
	if form.Main {
		return said(h.Builds.MoveToMain(r, form.Commit, form.Wait))
	}
	return said(h.Builds.Switch(r, form.Commit, form.Wait))
}

// FollowReleases takes this Mac off main.
func (h *Handler) FollowReleases(*web.Request) *web.Response {
	if h.Builds == nil {
		return web.JSON(told{Message: notManaged})
	}
	return said(h.Builds.Releases())
}

func (h *Handler) BackBuild(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Wait bool `json:"wait"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Builds == nil {
		return web.JSON(told{Message: notManaged})
	}
	return said(h.Builds.Back(r, form.Wait))
}

func (h *Handler) CancelSwitch(*web.Request) *web.Response {
	if h.Builds == nil {
		return web.JSON(told{Message: notManaged})
	}
	return said(h.Builds.Cancel())
}

func (h *Handler) DismissFailed(*web.Request) *web.Response {
	if h.Builds == nil {
		return web.JSON(told{Message: notManaged})
	}
	return said(h.Builds.Dismiss())
}

const notManaged = "This Reel was started by itself, with no builds to switch between."
