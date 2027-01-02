package sqlite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A switch of builds is not confirmed until the new one has served. Until then the records can be
// returned to what they were: a build started under Holding keeps, beside the records, what a return
// takes, and the parent, which opens no database while a build runs, uses it or throws it away.
// Every function here does nothing twice, so a kill in the middle only has it run anew.

// switching is the note that stays after the migrations of a switch.
const switching = "switching.json"

// Option changes how the records are opened.
type Option func(*opening)

type opening struct {
	hold bool
	more []db.Migration
}

// Holding keeps what a return takes after a migration, until Confirm or Return.
func Holding() Option { return func(o *opening) { o.hold = true } }

// Newer adds migrations past those of this build. For tests of a switch, where it stands for a
// build of a later commit.
func Newer(more ...db.Migration) Option {
	return func(o *opening) { o.more = append(o.more, more...) }
}

// Held is the copy made before the migrations of a switch that is not confirmed; ok is false when
// there was none, so there is nothing to return.
func Held(dir string) (copied string, ok bool, err error) {
	n, ok, err := readNote(filepath.Join(dir, switching))
	return n.Copy, ok, err
}

// Return puts the records back as they were before a switch that was not confirmed: after a
// migration that was cut off, and after one that was done.
func Return(dir string) error {
	unlock, err := lockRecords(dir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := putBack(dir, hooks{}); err != nil {
		return err
	}
	n, ok, err := readNote(filepath.Join(dir, switching))
	if err != nil || !ok {
		return err
	}
	// The note of a migration under way stands until the copy is back, and has the next start finish.
	if err := writeNote(dir, n); err != nil {
		return err
	}
	if err := Confirm(dir); err != nil {
		return err
	}
	return putBack(dir, hooks{})
}

// Confirm throws away what a return would have taken.
func Confirm(dir string) error {
	err := os.Remove(filepath.Join(dir, switching))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(err, synced(dir))
}

// Keep returns the name of a copy of the records as they are, "" where there are none yet.
func Keep(ctx context.Context, dir string) (name string, err error) {
	unlock, err := lockRecords(dir)
	if err != nil {
		return "", err
	}
	defer unlock()
	records := filepath.Join(dir, File)
	if err := putBack(dir, hooks{}); err != nil {
		return "", err
	}
	if err := rollBack(ctx, records); err != nil {
		return "", err
	}
	ran, err := applied(ctx, records)
	if err != nil || len(ran) == 0 {
		return "", err
	}
	path, err := keepCopy(ctx, dir, slices.Max(ran), time.Now())
	if err != nil {
		return "", fmt.Errorf("no copy of the records could be made: %w", err)
	}
	return filepath.Base(path), nil
}

// Settled is a fingerprint of what the records hold beside the journal, by which a switch tells whether something was done that no
// event says, as a folder connected or a message claimed to be sent. Every table and column counts, so that a new one does by itself,
// but for: events, which LastWork judges; observations, written beside an event; silences, sqlite_sequence and two columns of
// machine, Reel's own notes, written with nobody acting and made again. It is compared between a parent and a build of maybe another
// commit: where they count otherwise, it differs, and nothing is done by itself. An error is never taken for a fingerprint. The
// records may be open meanwhile.
func Settled(ctx context.Context, dir string) (sum string, err error) {
	d, err := readOnly(filepath.Join(dir, File))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	// One transaction, so that every table is read as of one moment.
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	tables, err := texts(ctx, tx, "select name from sqlite_schema where type = 'table' and name not in ('events', 'observations', 'silences', 'sqlite_sequence') order by name")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, name := range tables {
		var skip []string
		if name == "machine" {
			skip = []string{"notices_after", "shared_folder"}
		}
		quoted := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		columns, err := texts(ctx, tx, "select name from pragma_table_info('"+strings.ReplaceAll(name, "'", "''")+"')")
		if err != nil {
			return "", err
		}
		columns = slices.DeleteFunc(columns, func(c string) bool { return slices.Contains(skip, c) })
		fmt.Fprintf(h, "table %q %q\n", name, columns)
		if err := rowsInto(ctx, h, tx, "select * from "+quoted+" order by rowid", skip...); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// LastWork is the number of the last event of the journal that going back would lose. A reading of the
// reviews or checks of a pull request, of a card, of the team's channel or of who asks for a review is none: it is read again, and so is the person
// asked about a message. The records may be open meanwhile.
func LastWork(ctx context.Context, dir string) (last int64, err error) {
	d, err := readOnly(filepath.Join(dir, File))
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	err = d.QueryRowContext(ctx, "select coalesce(max(seq), 0) from events where type not in (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		nodes.PullReviews, nodes.PullReviewsUnread, nodes.PullChecks, external.CardFound, external.CardUnread,
		external.MessageAsks, external.ChannelHeard, external.ChannelUnread,
		external.IncomingRequest, external.IncomingRead, external.IncomingUnread, external.IncomingTold).Scan(&last)
	return last, err
}

// Rewind puts the named copy in place of the records, which are kept beside. It does nothing where
// the records are those of the copy.
func Rewind(ctx context.Context, dir, name string) error {
	unlock, err := lockRecords(dir)
	if err != nil {
		return err
	}
	defer unlock()
	records := filepath.Join(dir, File)
	if err := putBack(dir, hooks{}); err != nil {
		return err
	}
	if err := rollBack(ctx, records); err != nil {
		return err
	}
	if name != filepath.Base(name) {
		return fmt.Errorf("%q is no copy of the records", name)
	}
	// Asked before anything is noted: a note of a copy that is gone would keep every build out.
	if _, err := os.Stat(filepath.Join(BackupsDir(dir), name)); err != nil {
		return fmt.Errorf("the copy to put back: %w", err)
	}
	if same(ctx, filepath.Join(BackupsDir(dir), name), records) {
		return nil
	}
	if err := writeNote(dir, pendingNote{Copy: name, Failed: copyPrefix + "failed-" + time.Now().UTC().Format(copyStamp) + ".db"}); err != nil {
		return err
	}
	return putBack(dir, hooks{})
}

// CopyTo writes a copy of the records of dir as the database of the empty data directory to. The
// records may be open meanwhile.
func CopyTo(ctx context.Context, dir, to string) error {
	return vacuumInto(ctx, filepath.Join(dir, File), filepath.Join(to, File))
}
