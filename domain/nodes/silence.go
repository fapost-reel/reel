package nodes

import (
	"context"
	"errors"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// Silence is what does not answer, by a key: since when, and in how many looks. It is kept with the records,
// since a Mac that is shut every night never has a day of it in one piece.
type Silence struct {
	What  string
	Since time.Time
	Looks int
}

// silentLooks is how many looks have to fail: one before a Mac falls asleep and one before its network is
// back are no day of silence.
const silentLooks = 3

// Silent notes that what the key names did not answer, and reports whether it has not for as long as patience.
func (e *Engine) Silent(ctx context.Context, what string, patience time.Duration) (long bool, err error) {
	err = e.write(ctx, journal.Reel, func(c *change) error {
		s, err := c.Silence(what)
		if errors.Is(err, ErrNotFound) {
			s = Silence{What: what, Since: e.Now()}
		} else if err != nil {
			return err
		}
		s.Looks++
		long = s.Looks >= silentLooks && e.Now().Sub(s.Since) >= patience
		return c.PutSilence(s)
	})
	return long, err
}

// Heard notes that it answered.
func (e *Engine) Heard(ctx context.Context, what string) error {
	err := e.Store.Read(ctx, func(tx Tx) error { _, err := tx.Silence(what); return err })
	if errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	return e.write(ctx, journal.Reel, func(c *change) error { return c.DropSilence(what) })
}
