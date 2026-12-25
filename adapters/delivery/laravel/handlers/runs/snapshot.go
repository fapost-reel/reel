package runs

import (
	"fmt"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ask is what the address and the headers of a request name.
type ask struct {
	project, run, node string
	after, before      int64
}

// snapshot is everything of one page as one transaction saw it. The artifacts of the node have no
// text yet: contents do not change, so they are read afterwards.
type snapshot struct {
	frame frame.Frame
	run   *Run
	// sent is the digest of what the run sent.
	sent string
	// criteria is the digest of the document that states the run's criteria.
	criteria string
	// issue is the number the run's work is sent with, card the digest of what its task keeps of it.
	issue, card string
	node        *Node
	journal     Journal
	waiting     *Waiting
	talk        *Talk
	// task is that of the run shown.
	task string
	// newest is the run a project's address leads to; nothing else is loaded then.
	newest string
}

func (h *Handler) load(tx nodes.Tx, a ask) (s snapshot, err error) {
	if s.frame, err = frame.Load(tx, a.project, h.Now()); err != nil {
		return s, err
	}
	if a.run == "" {
		if s.frame.Newest != "" {
			s.newest = s.frame.Newest
			return s, nil
		}
		s.journal, err = loadJournal(tx, a)
		return s, err
	}
	run, err := tx.Run(a.run)
	if err != nil {
		return s, err
	}
	if run.Project != a.project {
		return s, fmt.Errorf("%w: the run is of another project", nodes.ErrNotFound)
	}
	made, err := loadRun(tx, run, s.frame.Now)
	if err != nil {
		return s, err
	}
	s.run, s.sent, s.criteria, s.task = &made.Run, made.sent, made.criteria, run.Task
	if s.talk, err = loadTalk(tx, run, made); err != nil {
		return s, err
	}
	if s.issue = run.Issue; s.issue != "" {
		if s.card, err = cardDigest(tx, a.project, run.Task); err != nil {
			return s, err
		}
	}
	if s.waiting, err = loadWaiting(tx, run, made.nodes); err != nil {
		return s, err
	}
	if s.node, err = loadNode(tx, made, a.node); err != nil {
		return s, err
	}
	s.journal, err = loadJournal(tx, a)
	return s, err
}
