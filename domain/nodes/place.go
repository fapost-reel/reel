package nodes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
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

// TrackerPlace is where the cards of a folder are to stand, as Reel asked a tracker to make it: a project of YouTrack
// or of GitHub.
type TrackerPlace struct {
	State PlaceState
	// Kind is the tracker's, Owner and Repository whose it was asked for where the tracker keeps its places by them: the
	// folder may have another origin since.
	Kind, Owner, Repository string
	// Short is "" where the tracker knows a place by its name alone.
	Address, Name, Short, Template string
	// By is the id of the account it was asked for as, and Login its name then.
	By, Login string
	// ID is the tracker's own, once the place is made, and Page where a person opens it, "" where the section needs none.
	ID, Page string
	At       time.Time
}

// Named is what a person knows the place by.
func (p TrackerPlace) Named() string { return cmp.Or(p.Short, p.Name) }

// firstKind is the tracker there was before a record said which.
const firstKind = "youtrack"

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
	// These came later: a record without a kind is of the first.
	Kind       string `json:"kind"`
	Owner      string `json:"owner,omitempty"`
	Repository string `json:"repository,omitempty"`
	Page       string `json:"page,omitempty"`
}

// FolderPlace is the TrackerPlace of a folder as it is kept. It is the folder's and no project's, so that it outlives a
// connection that was given up, and is there for the project the folder becomes.
type FolderPlace struct {
	// Path is the folder by its real name; there is one place of a folder.
	Path string
	// Content is the place as JSON with its form.
	Content string
}

// folderPlace is the one of the folder among those there are.
func folderPlace(tx Tx, path string) (FolderPlace, bool, error) {
	all, err := tx.FolderPlaces()
	at := slices.IndexFunc(all, func(p FolderPlace) bool { return SameFolder(p.Path, path) })
	if at < 0 {
		return FolderPlace{Path: RealFolder(path)}, false, err
	}
	return all[at], true, err
}

// PlaceOf is the place Reel made for the cards of a folder last, or asked for; the zero one for none.
func PlaceOf(tx Tx, folder string) (TrackerPlace, error) {
	of, there, err := folderPlace(tx, folder)
	if err != nil || !there {
		return TrackerPlace{}, err
	}
	return of.read()
}

func (p FolderPlace) read() (TrackerPlace, error) {
	var kept keptPlace
	err := json.Unmarshal([]byte(p.Content), &kept)
	if err == nil {
		err = kept.known()
	}
	if err != nil {
		return TrackerPlace{}, fmt.Errorf("the project that Reel made in a tracker cannot be read: %w", err)
	}
	return TrackerPlace{kept.State, cmp.Or(kept.Kind, firstKind), kept.Owner, kept.Repository, kept.Address, kept.Name, kept.Short, kept.Template, kept.By, kept.Login, kept.ID, kept.Page, kept.At}, nil
}

// AskPlace records that a place is asked for, before the request goes. While it is not known how that ended no other
// is asked for: the first may be there.
func (e *Engine) AskPlace(ctx context.Context, folder string, place TrackerPlace) error {
	return e.placed(ctx, journal.Person, folder, func(was TrackerPlace) (TrackerPlace, string, error) {
		if was.State == PlaceAsked {
			return was, "", fmt.Errorf("%w: it is not known yet whether %s was made at %s: settle that first", ErrRefused, was.Named(), was.Address)
		}
		place.State, place.ID, place.Page = PlaceAsked, "", ""
		return place, "place.asked", nil
	})
}

// PlaceMade records that the place asked for is there, under this id of the tracker, and where a person opens it.
func (e *Engine) PlaceMade(ctx context.Context, folder string, asked TrackerPlace, id, page string, by journal.Actor) error {
	return e.placed(ctx, by, folder, func(was TrackerPlace) (TrackerPlace, string, error) {
		if err := was.stillAsked(asked); err != nil {
			return was, "", err
		}
		was.State, was.ID, was.Page = PlaceMade, id, page
		return was, "place.made", nil
	})
}

// DropPlace records that the place asked for is not there, or is not the one asked for.
func (e *Engine) DropPlace(ctx context.Context, folder string, asked TrackerPlace, why string, by journal.Actor) error {
	return e.placed(ctx, by, folder, func(was TrackerPlace) (TrackerPlace, string, error) {
		if err := was.stillAsked(asked); err != nil {
			return was, "", err
		}
		return TrackerPlace{}, "place.dropped", nil
	}, why)
}

func (p TrackerPlace) stillAsked(asked TrackerPlace) error {
	of := func(p TrackerPlace) [6]string {
		return [6]string{p.Kind, p.Owner, p.Repository, p.Address, p.Short, p.Name}
	}
	if p.State != PlaceAsked || of(p) != of(asked) {
		return fmt.Errorf("%w: %s is not what is asked for any more; read the page again", ErrRefused, asked.Named())
	}
	return nil
}

// placed changes the place of a folder and writes the event that says so, with why where there is one. The event is of
// the project the folder is, and names the folder that is none.
func (e *Engine) placed(ctx context.Context, by journal.Actor, folder string, to func(was TrackerPlace) (TrackerPlace, string, error), why ...string) error {
	return e.write(ctx, by, func(c *change) error {
		of, there, err := folderPlace(c, folder)
		if err != nil {
			return err
		}
		var was TrackerPlace
		if there {
			if was, err = of.read(); err != nil {
				return err
			}
		}
		now, event, err := to(was)
		if err != nil {
			return err
		}
		named := now
		if now.State == "" {
			named = was
			err = c.DropFolderPlace(of.Path)
		} else {
			var kept []byte
			if kept, err = json.Marshal(keptPlace{thisForm, now.State, now.Address, now.Name, now.Short, now.Template, now.By, now.Login, now.ID, c.now, now.Kind, now.Owner, now.Repository, now.Page}); err == nil {
				of.Content = string(kept)
				err = c.PutFolderPlace(of)
			}
		}
		if err != nil {
			return err
		}
		projects, err := c.Projects()
		if err != nil {
			return err
		}
		scope, reason := journal.Scope{}, named.Named()+" at "+named.Address
		if at := slices.IndexFunc(projects, func(p Project) bool { return SameFolder(p.Path, folder) }); at >= 0 {
			scope.Project = projects[at].ID
		} else {
			reason += " for " + of.Path
		}
		for _, w := range why {
			reason += ": " + w
		}
		return c.event(scope, event, reason)
	})
}
