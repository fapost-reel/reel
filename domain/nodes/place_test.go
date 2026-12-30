package nodes_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func book() nodes.TrackerPlace {
	return nodes.TrackerPlace{Kind: "youtrack", Address: "https://team.youtrack.cloud", Name: "Bookshelf", Short: "BOOK", Template: "scrum", By: "1-7", Login: "olena"}
}

// app is the folder of the harness's project.
const app = "/work/app"

func (h *harness) place(folder string) (place nodes.TrackerPlace) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { place, err = nodes.PlaceOf(tx, folder); return err }))
	return place
}

func (h *harness) placeEvents() (out []string) {
	for _, e := range h.events() {
		if strings.HasPrefix(e.Type, "place.") {
			out = append(out, e.Type+" by "+string(e.Actor)+": "+e.Reason)
		}
	}
	return out
}

// What was asked for stands until it is known how it ended, and nothing else is asked for meanwhile.
func TestAPlaceStaysAskedForUntilItIsKnownHowItEnded(t *testing.T) {
	h := newHarness(t, nodes.Off)
	if place := h.place(app); place != (nodes.TrackerPlace{}) {
		t.Fatalf("%+v", place)
	}
	h.must(h.engine.AskPlace(h.ctx, app, book()))
	want := book()
	want.State, want.At = nodes.PlaceAsked, h.place(app).At
	if got := h.place(app); got != want || got.At.IsZero() {
		t.Fatalf("%+v", got)
	}
	other := book()
	other.Short = "SHELF"
	for name, p := range map[string]nodes.TrackerPlace{"the same": book(), "another": other} {
		if err := h.engine.AskPlace(h.ctx, app, p); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "BOOK") {
			t.Errorf("%s while one is asked for: %v", name, err)
		}
	}
	// An answer about another place, from a page that is old, settles nothing.
	if err := h.engine.PlaceMade(h.ctx, app, other, "0-1", "", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("made another: %v", err)
	}
	if err := h.engine.DropPlace(h.ctx, app, other, "no", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("dropped another: %v", err)
	}
	h.must(h.engine.PlaceMade(h.ctx, app, book(), "0-12", "", journal.Reel))
	want.State, want.ID, want.At = nodes.PlaceMade, "0-12", h.place(app).At
	if got := h.place(app); got != want {
		t.Errorf("%+v", got)
	}
	if err := h.engine.DropPlace(h.ctx, app, book(), "no", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a place that is there was dropped: %v", err)
	}
	// A second one may be made, and the first stays in the journal.
	h.must(h.engine.AskPlace(h.ctx, app, other))
	h.must(h.engine.DropPlace(h.ctx, app, other, "YouTrack did not take the short id", journal.Reel))
	if got := h.place(app); got != (nodes.TrackerPlace{}) {
		t.Errorf("%+v", got)
	}
	at := " at https://team.youtrack.cloud"
	if got, want := h.placeEvents(), []string{"place.asked by person: BOOK" + at, "place.made by reel: BOOK" + at, "place.asked by person: SHELF" + at,
		"place.dropped by reel: SHELF" + at + ": YouTrack did not take the short id"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestAPlaceSaysInWhatFormItIsKept(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.AskPlace(h.ctx, app, book()))
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		all, err := tx.FolderPlaces()
		if len(all) != 1 || all[0].Path != app ||
			!strings.HasPrefix(all[0].Content, `{"schema":1,"state":"asked","address":"https://team.youtrack.cloud","name":"Bookshelf","short":"BOOK","template":"scrum","by":"1-7","login":"olena",`) {
			t.Errorf("kept as %+v", all)
		}
		return err
	}))
	// One kept before there was another tracker is of YouTrack.
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.PutFolderPlace(nodes.FolderPlace{Path: app, Content: `{"schema":1,"state":"made","address":"https://team.youtrack.cloud","name":"Bookshelf","short":"BOOK","template":"","by":"1-7","login":"olena","id":"0-1","at":"2026-12-29T10:00:00Z"}`})
	}))
	if place := h.place(app); place.Kind != "youtrack" || place.Named() != "BOOK" || place.ID != "0-1" {
		t.Errorf("%+v", place)
	}
	for _, kept := range []string{`{"schema":2,"state":"asked"}`, `{`} {
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.PutFolderPlace(nodes.FolderPlace{Path: app, Content: kept}) }))
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
			if place, err := nodes.PlaceOf(tx, app); err == nil || place != (nodes.TrackerPlace{}) {
				t.Errorf("%s is read as %+v, %v", kept, place, err)
			}
			return nil
		}))
		// Nothing is asked for over what cannot be read: a place may be there.
		if err := h.engine.AskPlace(h.ctx, app, book()); err == nil {
			t.Errorf("asked for over %s", kept)
		}
	}
}

// AC-06: a place belongs to the folder. It is there under any name of it, before the folder is a project and after,
// and nothing that is done with the connection or the project takes it away.
func TestAPlaceStaysWithItsFolder(t *testing.T) {
	h := newHarness(t, nodes.Off)
	folder := nodes.RealFolder(t.TempDir())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	h.must(h.engine.AskPlace(h.ctx, link, book()))
	stays := func(after string, state nodes.PlaceState) {
		t.Helper()
		for _, path := range []string{folder, link} {
			if got := h.place(path); got.State != state || got.Short != "BOOK" || got.By != "1-7" {
				t.Errorf("after %s, at %s: %+v", after, path, got)
			}
		}
	}
	stays("the request", nodes.PlaceAsked)
	if err := h.engine.AskPlace(h.ctx, folder, book()); !refused(err) {
		t.Errorf("asked for twice: %v", err)
	}
	if got := h.place(app); got != (nodes.TrackerPlace{}) {
		t.Errorf("another folder has it: %+v", got)
	}
	// What is asked for in a tracker connects nothing.
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		all, err := tx.Connections()
		if len(all) != 0 {
			t.Errorf("being connected: %+v", all)
		}
		return err
	}))
	h.must(h.engine.KeepReading(h.ctx, folder, "", []byte("x")))
	h.must(h.engine.ForgetConnection(h.ctx, folder))
	stays("“Forget it”", nodes.PlaceAsked)
	h.must(h.engine.KeepConnection(h.ctx, folder, "olena"))
	stays("“Connect”", nodes.PlaceAsked)
	h.must(h.engine.PlaceMade(h.ctx, folder, book(), "0-7", "", journal.Person))
	h.must(h.engine.ForgetConnection(h.ctx, link))
	stays("“Take it back”", nodes.PlaceMade)

	p, err := h.engine.AddProject(h.ctx, link)
	h.must(err)
	stays("the folder was added", nodes.PlaceMade)
	h.must(h.engine.DisconnectProject(h.ctx, p.ID))
	stays("it was disconnected", nodes.PlaceMade)
	_, err = h.engine.AddProject(h.ctx, folder)
	h.must(err)
	stays("it was added again", nodes.PlaceMade)

	// The journal says of which project a place is, and names a folder that is none.
	other := book()
	other.Short = "SHELF"
	h.must(h.engine.AskPlace(h.ctx, folder, other))
	at := " at https://team.youtrack.cloud"
	var got []string
	for _, e := range h.events() {
		if strings.HasPrefix(e.Type, "place.") {
			got = append(got, strings.Join([]string{e.Type, e.Project, e.Reason}, "|"))
		}
	}
	if want := []string{"place.asked||BOOK" + at + " for " + folder, "place.made||BOOK" + at + " for " + folder, "place.asked|" + p.ID + "|SHELF" + at}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	h.must(h.engine.DropPlace(h.ctx, folder, other, "no", journal.Person))
	if got := h.place(link); got != (nodes.TrackerPlace{}) {
		t.Errorf("%+v", got)
	}
}

// AC-06: a place with no short id is known by its name, and by whose it was asked for: an answer about one of the same
// name elsewhere settles nothing.
func TestAPlaceWithoutAShortIDIsKnownByItsNameAndOwner(t *testing.T) {
	h := newHarness(t, nodes.Off)
	shop := nodes.TrackerPlace{Kind: "github", Owner: "acme", Repository: "shop", Address: "https://api.github.com", Name: "Shop", By: "olena", Login: "olena"}
	h.must(h.engine.AskPlace(h.ctx, app, shop))
	if err := h.engine.AskPlace(h.ctx, app, book()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "whether Shop was made") {
		t.Errorf("another while one is asked for: %v", err)
	}
	for name, change := range map[string]func(*nodes.TrackerPlace){
		"another name":       func(p *nodes.TrackerPlace) { p.Name = "Shop 2" },
		"another owner":      func(p *nodes.TrackerPlace) { p.Owner = "other" },
		"another repository": func(p *nodes.TrackerPlace) { p.Repository = "other" },
		"another tracker":    func(p *nodes.TrackerPlace) { p.Kind = "youtrack" },
	} {
		other := shop
		change(&other)
		if err := h.engine.PlaceMade(h.ctx, app, other, "PVT_1", "", journal.Person); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.must(h.engine.PlaceMade(h.ctx, app, shop, "PVT_1", "https://github.com/orgs/acme/projects/3", journal.Reel))
	want := shop
	want.State, want.ID, want.Page, want.At = nodes.PlaceMade, "PVT_1", "https://github.com/orgs/acme/projects/3", h.place(app).At
	if got := h.place(app); got != want {
		t.Errorf("%+v", got)
	}
	if got, want := h.placeEvents(), []string{"place.asked by person: Shop at https://api.github.com", "place.made by reel: Shop at https://api.github.com"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
