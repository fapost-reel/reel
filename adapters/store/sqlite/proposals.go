package sqlite

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

const proposalColumns = "project_id, run_id, task_id, kind, seen, body, reason, conversation, client, made_at, state, outcome, settled_by, settled_at"

// proposalRecords are what agents propose a person to press. What a proposal is of is written once,
// and its state leaves open once.
var proposalRecords = []string{
	`create table proposals (
		id integer primary key autoincrement, project_id text not null references projects (id), run_id text not null,
		task_id text not null, kind text not null, seen text not null, body text not null, reason text not null,
		conversation text not null, client text not null, made_at text not null,
		state text not null check (state in ('open', 'taken', 'declined', 'refused', 'replaced')),
		outcome text not null, settled_by text not null, settled_at text not null) strict`,
	"create index proposals_of_project on proposals (project_id, state)",
	"create trigger proposals_kept before delete on proposals begin select raise(abort, 'nothing is deleted'); end",
	"create trigger proposals_identity before update on proposals when new.id is not old.id or new.project_id is not old.project_id or new.run_id is not old.run_id or new.task_id is not old.task_id or new.kind is not old.kind or new.seen is not old.seen or new.body is not old.body or new.reason is not old.reason or new.conversation is not old.conversation or new.client is not old.client or new.made_at is not old.made_at begin select raise(abort, 'written once'); end",
	"create trigger proposals_finished before update on proposals when old.state <> 'open' or new.state = 'open' begin select raise(abort, 'the proposal is settled once'); end",
}

func scanProposal(s scanner) (p nodes.Proposal, err error) {
	var body, made, settled string
	err = s.Scan(&p.ID, &p.Project, &p.Run, &p.Task, &p.Kind, &p.Seen, &body, &p.Reason, &p.Conversation, &p.Client, &made,
		&p.State, &p.Outcome, &p.SettledBy, &settled)
	if err != nil {
		return p, err
	}
	p.MadeAt = moment(made)
	if settled != "" {
		p.SettledAt = moment(settled)
	}
	return p, json.Unmarshal([]byte(body), &p.Body)
}

func (t *tx) AddProposal(p nodes.Proposal) (id int64, err error) {
	body, err := json.Marshal(p.Body)
	if err != nil {
		return 0, err
	}
	settled := ""
	if !p.SettledAt.IsZero() {
		settled = stamp(p.SettledAt)
	}
	err = t.on.QueryRowContext(t.ctx, "insert into proposals ("+proposalColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?) returning id",
		p.Project, p.Run, p.Task, p.Kind, p.Seen, string(body), p.Reason, p.Conversation, p.Client, stamp(p.MadeAt),
		p.State, p.Outcome, p.SettledBy, settled).Scan(&id)
	return id, refusal(err)
}

func (t *tx) Proposal(id int64) (nodes.Proposal, error) {
	return one(t, scanProposal, "select id, "+proposalColumns+" from proposals where id = ?", id)
}

func (t *tx) Proposals(f nodes.ProposalFilter) ([]nodes.Proposal, error) {
	where, args, order, limit := "1", []any{}, "id", -1
	if f.Project != "" {
		where, args = where+" and project_id = ?", append(args, f.Project)
	}
	if f.Open {
		where += " and state = 'open'"
	}
	if f.Settled {
		// The stamps are no text to sort: a fraction of a second is as long as it needs to be.
		where, order = where+" and state <> 'open'", "julianday(settled_at) desc, id desc"
		if f.Limit > 0 {
			limit = f.Limit
		}
	}
	return list(t, scanProposal, "select id, "+proposalColumns+" from proposals where "+where+" order by "+order+" limit ?", append(args, limit)...)
}

func (t *tx) SettleProposal(id int64, state nodes.ProposalState, outcome string, by journal.Actor, at time.Time) error {
	if _, err := t.Proposal(id); err != nil {
		return err
	}
	res, err := t.on.ExecContext(t.ctx, "update proposals set state = ?, outcome = ?, settled_by = ?, settled_at = ? where id = ? and state = 'open'",
		state, outcome, by, stamp(at), id)
	if err != nil {
		return refusal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return fmt.Errorf("%w: the proposal was decided already", nodes.ErrRefused)
}
