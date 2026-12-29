package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// PlaceState is how far a place in a tracker is known to be made.
type PlaceState string

const (
	// PlaceAsked says that the one request may have gone: whether the place is there is not known yet. PlaceMade says
	// that it is.
	PlaceAsked PlaceState = "asked"
	PlaceMade  PlaceState = "made"
)

// TrackerPlace is where the cards of a project are to stand, as Reel asked a tracker to make it: a project of YouTrack.
type TrackerPlace struct {
	State                          PlaceState
	Address, Name, Short, Template string
	// By is the id of the account it was asked for as, and Login its name then.
	By, Login string
	// ID is the tracker's own, once the place is made.
	ID string
	At time.Time
}

type keptPlace struct {
	keptForm
	State    PlaceState `json:"state"`
	Address  string     `json:"address"`
	Name     string     `json:"name"`
	Short    string     `json:"short"`
	Template string     `json:"template"`
	By       string     `json:"by"`
	Login    string     `json:"login"`
	ID       string     `json:"id"`
	At       time.Time  `json:"at"`
}

// PlaceOf is the place Reel made for a project last, or asked for; the zero one for none.
func PlaceOf(p Project) (TrackerPlace, error) {
	if p.BoardPlace == "" {
		return TrackerPlace{}, nil
	}
	var kept keptPlace
	err := json.Unmarshal([]byte(p.BoardPlace), &kept)
	if err == nil {
		err = kept.known()
	}
	if err != nil {
		return TrackerPlace{}, fmt.Errorf("the project that Reel made in a tracker cannot be read: %w", err)
	}
	return TrackerPlace{kept.State, kept.Address, kept.Name, kept.Short, kept.Template, kept.By, kept.Login, kept.ID, kept.At}, nil
}

// AskPlace records that a place is asked for, before the request goes. While it is not known how that ended no other
// is asked for: the first may be there.
func (e *Engine) AskPlace(ctx context.Context, project string, place TrackerPlace) error {
	return e.placed(ctx, journal.Person, project, func(was TrackerPlace) (TrackerPlace, string, error) {
		if was.State == PlaceAsked {
			return was, "", fmt.Errorf("%w: it is not known yet whether %s was made at %s: settle that first", ErrRefused, was.Short, was.Address)
		}
		place.State, place.ID = PlaceAsked, ""
		return place, "place.asked", nil
	})
}

// PlaceMade records that the place asked for is there, under this id of the tracker.
func (e *Engine) PlaceMade(ctx context.Context, project string, asked TrackerPlace, id string, by journal.Actor) error {
	return e.placed(ctx, by, project, func(was TrackerPlace) (TrackerPlace, string, error) {
		if err := was.stillAsked(asked); err != nil {
			return was, "", err
		}
		was.State, was.ID = PlaceMade, id
		return was, "place.made", nil
	})
}

// DropPlace records that the place asked for is not there, or is not the one asked for.
func (e *Engine) DropPlace(ctx context.Context, project string, asked TrackerPlace, why string, by journal.Actor) error {
	return e.placed(ctx, by, project, func(was TrackerPlace) (TrackerPlace, string, error) {
		if err := was.stillAsked(asked); err != nil {
			return was, "", err
		}
		return TrackerPlace{}, "place.dropped", nil
	}, why)
}

func (p TrackerPlace) stillAsked(asked TrackerPlace) error {
	if p.State != PlaceAsked || p.Short != asked.Short || p.Address != asked.Address {
		return fmt.Errorf("%w: %s is not what is asked for any more; read the page again", ErrRefused, asked.Short)
	}
	return nil
}

// placed changes the place of a project and writes the event that says so, with why where there is one.
func (e *Engine) placed(ctx context.Context, by journal.Actor, project string, to func(was TrackerPlace) (TrackerPlace, string, error), why ...string) error {
	return e.write(ctx, by, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		was, err := PlaceOf(p)
		if err != nil {
			return err
		}
		now, event, err := to(was)
		if err != nil {
			return err
		}
		named := now
		p.BoardPlace = ""
		if now.State == "" {
			named = was
		} else {
			kept, err := json.Marshal(keptPlace{thisForm, now.State, now.Address, now.Name, now.Short, now.Template, now.By, now.Login, now.ID, c.now})
			if err != nil {
				return err
			}
			p.BoardPlace = string(kept)
		}
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		reason := named.Short + " at " + named.Address
		for _, w := range why {
			reason += ": " + w
		}
		return c.event(journal.Scope{Project: project}, event, reason)
	})
}
