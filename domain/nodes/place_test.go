package nodes_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func book() nodes.TrackerPlace {
	return nodes.TrackerPlace{Address: "https://team.youtrack.cloud", Name: "Bookshelf", Short: "BOOK", Template: "scrum", By: "1-7", Login: "olena"}
}

func (h *harness) place() nodes.TrackerPlace {
	h.Helper()
	var p nodes.Project
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(h.project); return err }))
	place, err := nodes.PlaceOf(p)
	h.must(err)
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
	if place := h.place(); place != (nodes.TrackerPlace{}) {
		t.Fatalf("%+v", place)
	}
	h.must(h.engine.AskPlace(h.ctx, h.project, book()))
	want := book()
	want.State, want.At = nodes.PlaceAsked, h.place().At
	if got := h.place(); got != want || got.At.IsZero() {
		t.Fatalf("%+v", got)
	}
	other := book()
	other.Short = "SHELF"
	for name, p := range map[string]nodes.TrackerPlace{"the same": book(), "another": other} {
		if err := h.engine.AskPlace(h.ctx, h.project, p); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "BOOK") {
			t.Errorf("%s while one is asked for: %v", name, err)
		}
	}
	// An answer about another place, from a page that is old, settles nothing.
	if err := h.engine.PlaceMade(h.ctx, h.project, other, "0-1", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("made another: %v", err)
	}
	if err := h.engine.DropPlace(h.ctx, h.project, other, "no", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("dropped another: %v", err)
	}
	h.must(h.engine.PlaceMade(h.ctx, h.project, book(), "0-12", journal.Reel))
	want.State, want.ID, want.At = nodes.PlaceMade, "0-12", h.place().At
	if got := h.place(); got != want {
		t.Errorf("%+v", got)
	}
	if err := h.engine.DropPlace(h.ctx, h.project, book(), "no", journal.Person); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a place that is there was dropped: %v", err)
	}
	// A second one may be made, and the first stays in the journal.
	h.must(h.engine.AskPlace(h.ctx, h.project, other))
	h.must(h.engine.DropPlace(h.ctx, h.project, other, "YouTrack did not take the short id", journal.Reel))
	if got := h.place(); got != (nodes.TrackerPlace{}) {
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
	h.must(h.engine.AskPlace(h.ctx, h.project, book()))
	var p nodes.Project
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(h.project); return err }))
	if !strings.HasPrefix(p.BoardPlace, `{"schema":1,"state":"asked","address":"https://team.youtrack.cloud","name":"Bookshelf","short":"BOOK","template":"scrum","by":"1-7","login":"olena",`) {
		t.Errorf("kept as %s", p.BoardPlace)
	}
	for _, kept := range []string{`{"schema":2,"state":"asked"}`, `{`} {
		if place, err := nodes.PlaceOf(nodes.Project{BoardPlace: kept}); err == nil || place != (nodes.TrackerPlace{}) {
			t.Errorf("%s is read as %+v, %v", kept, place, err)
		}
	}
}
