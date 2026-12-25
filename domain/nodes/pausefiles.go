package nodes

import (
	"context"
	"encoding/json"

	"github.com/fapost-reel/reel/domain/journal"
)

// RunFiles is the event by which a run keeps what its files were when a pause began.
const RunFiles = "run.files"

// filesNamed is how many files such a record names at the most; past it the tree alone is kept.
const filesNamed = 2000

// PausedFiles are the files of a run as a pause found them.
type PausedFiles struct {
	Schema int `json:"schema"`
	// Stop is the number of the event by which the run began to wait.
	Stop int64  `json:"stop"`
	Tree string `json:"tree"`
	// Files are those that differ from the run's base commit, each with its mode and hash.
	Files map[string]string `json:"files"`
	// Unnamed says that there were too many of them to keep.
	Unnamed bool `json:"unnamed"`
}

// PauseAt is the number of the event by which a run that is paused began to wait, 0 for any other run.
func PauseAt(tx Tx, r Run) (stop int64, err error) {
	if r.Status != RunWaiting || r.Need != NeedPaused {
		return 0, nil
	}
	events, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{"run." + string(RunWaiting)}, Limit: 1})
	for _, e := range events {
		stop = e.Seq
	}
	return stop, err
}

// KeepFiles writes the files of a run into its journal, once for a pause and only while that pause
// holds. It does nothing otherwise.
func (e *Engine) KeepFiles(ctx context.Context, run string, f PausedFiles) error {
	f.Schema = 1
	if len(f.Files) > filesNamed {
		f.Files, f.Unnamed = nil, true
	}
	record, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if stop, err := PauseAt(c, r); err != nil || stop == 0 || stop != f.Stop {
			return err
		}
		if _, kept, err := FilesAt(c, run, f.Stop); err != nil || kept {
			return err
		}
		return c.event(runScope(&r), RunFiles, string(record))
	})
}

// FilesAt is what was kept of the files of a run at the pause that began with the event stop. One that
// cannot be read was not kept.
func FilesAt(tx Tx, run string, stop int64) (PausedFiles, bool, error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{RunFiles}})
	for _, e := range events {
		var f PausedFiles
		if json.Unmarshal([]byte(e.Reason), &f) == nil && f.Schema == 1 && f.Stop == stop {
			return f, true, nil
		}
	}
	return PausedFiles{}, false, err
}
