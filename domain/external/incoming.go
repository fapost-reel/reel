package external

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
)

// The events of the review requests to the person. They stand under a project and no run, and are all the record there is.
const (
	// IncomingRequest is written when it changed whose turn a pull request is, or the person reviewed again. Its reason
	// is an Incoming.
	IncomingRequest = "incoming.request"
	// IncomingRead is written when a source was read for the first time, or again after IncomingUnread, which says why it
	// cannot be read or was not read to its end; and when one that was silent is not looked at any more. The reason of both
	// is an IncomingSource.
	IncomingRead   = "incoming.read"
	IncomingUnread = "incoming.unread"
	// IncomingTold is written when the person was told of a request or was not, in place of the event of any other
	// message: it is no work that going back to the build before would lose.
	IncomingTold = "incoming.told"
	// IncomingEvents begins each.
	IncomingEvents = "incoming."
)

const incomingSchema = 1

// Mention is a message of the team's channel that names the person and holds the address of a pull request. Its text
// is not known.
type Mention struct {
	At   time.Time `json:"at"`
	Link string    `json:"link,omitempty"`
}

// Incoming is a pull request the person was asked to review, by whichever way.
type Incoming struct {
	Schema int    `json:"schema"`
	Pull   string `json:"pull"`
	Number int    `json:"number"`
	Title  string `json:"title,omitempty"`
	Author string `json:"author,omitempty"`
	// As is the account who was asked.
	As string `json:"as"`
	// State is whose turn it is, "" when that is not known: Unread says why.
	State  State  `json:"state,omitempty"`
	Unread string `json:"unread,omitempty"`
	// Since is when the turn became that, zero when it is not known or is over. Reviewed is when the person reviewed last.
	Since    time.Time `json:"since,omitzero"`
	Reviewed time.Time `json:"reviewed,omitzero"`
	// Mention is what made it a request where the forge knows of none.
	Mention *Mention `json:"mention,omitempty"`
	// Quiet says that the person is not told of it.
	Quiet bool `json:"quiet,omitempty"`
}

// Reason is the record as the journal keeps it.
func (in Incoming) Reason() (string, error) {
	in.Schema = incomingSchema
	content, err := json.Marshal(in)
	return string(content), err
}

// ReadIncoming is the record of an IncomingRequest.
func ReadIncoming(e journal.Event) (in Incoming, err error) {
	if err := json.Unmarshal([]byte(e.Reason), &in); err != nil || in.Schema != incomingSchema {
		return in, fmt.Errorf("the record %d of a review request cannot be read", e.Seq)
	}
	return in, nil
}

// Same reports whether both are of one pull request and one account.
func (in Incoming) Same(other Incoming) bool {
	return in.Pull == other.Pull && strings.EqualFold(in.As, other.As)
}

// Asks reports whether the person is waited for.
func (in Incoming) Asks() bool { return in.State == New || in.State == FollowUp }

// Said is the request in a sentence.
func (in Incoming) Said() string {
	who, what := cmp.Or(in.Author, "Somebody"), strings.TrimSpace(fmt.Sprintf("#%d %s", in.Number, in.Title))
	if in.State == FollowUp {
		return "Back for your review: " + what + ", by " + who
	}
	return who + " asks for your review: " + what
}

// AskedOf is what a pull request asks of an account, false when it asks nothing: whose turn it is as RoundsOf has it. The
// forge's word goes first: a mention makes a request only where the forge never asked the account, and only until it
// reviewed. A review nobody asked for is none.
func AskedOf(login string, r forge.Reviews, mention *Mention) (in Incoming, asked bool) {
	is := func(w forge.Reviewer) bool {
		return login != "" && w.Kind == forge.ReviewerPerson && strings.EqualFold(w.Name, login)
	}
	if strings.EqualFold(login, r.Author) {
		return in, false
	}
	var requested time.Time
	for _, q := range r.Requests {
		if is(q.Who) {
			requested = q.At
		}
	}
	onForge := !requested.IsZero() || slices.ContainsFunc(r.Asked, is)
	if login == "" || !onForge && mention == nil {
		return in, false
	}
	in.As = login
	if !onForge {
		in.Mention = mention
		if !slices.ContainsFunc(r.Reviews, func(v forge.Review) bool { return is(v.Who) }) {
			me := forge.Reviewer{Name: login, Kind: forge.ReviewerPerson}
			r.Requests, r.Asked = append(slices.Clone(r.Requests), forge.Request{Who: me, At: mention.At}), append(slices.Clone(r.Asked), me)
		}
	}
	// Asked, taken back and never reviewed: nobody waits for it.
	in.State = Done
	for _, row := range RoundsOf(r, nil).Reviewers {
		if !is(row.Who) {
			continue
		}
		in.State = row.State
		if row.Count > 0 {
			in.Reviewed = row.Rounds[row.Count-1].Last
		}
		switch row.State {
		case New, FollowUp:
			in.Since = row.Rounds[len(row.Rounds)-1].Review.From
			// The last request counts: one taken back before it is over, and one after the fixes is news.
			if requested.After(in.Since) {
				in.Since = requested
			}
		case Author:
			in.Since = in.Reviewed
		case "":
			in.Unread = "the forge does not show whether anything was pushed after the review"
		}
	}
	return in, true
}

// KeptIncoming is a request as the newest event about it has it.
type KeptIncoming struct {
	Incoming
	Seq     int64
	Project string
}

// IncomingOf are the requests that the events tell of, each as the last one has it and in that order.
func IncomingOf(events []journal.Event) (out []KeptIncoming, err error) {
	for _, e := range events {
		if e.Type != IncomingRequest {
			continue
		}
		in, err := ReadIncoming(e)
		if err != nil {
			return nil, err
		}
		out = append(slices.DeleteFunc(out, func(k KeptIncoming) bool { return k.Same(in) }), KeptIncoming{in, e.Seq, e.Project})
	}
	return out, nil
}

// The kinds of a source.
const (
	SourceForge   = "forge"
	SourceChannel = "channel"
)

// IncomingSource is where requests are looked for.
type IncomingSource struct {
	Schema int    `json:"schema"`
	Kind   string `json:"kind"`
	// Name tells one source from another of its kind, by whose eyes it is read too: "" while that is not known.
	Name string `json:"name,omitempty"`
	Why  string `json:"why,omitempty"`
}

// ForgeSource is the Name of a forge: the repository there and the account it is read as.
func ForgeSource(repository, account string) string { return repository + " " + account }

// OfForge takes such a name apart; both are "" while it is not known.
func OfForge(name string) (repository, account string) {
	repository, account, _ = strings.Cut(name, " ")
	return repository, account
}

// Reason is the record as the journal keeps it.
func (s IncomingSource) Reason() (string, error) {
	s.Schema = incomingSchema
	content, err := json.Marshal(s)
	return string(content), err
}

// ReadSource is the record of an IncomingRead or an IncomingUnread.
func ReadSource(e journal.Event) (s IncomingSource, err error) {
	if err := json.Unmarshal([]byte(e.Reason), &s); err != nil || s.Schema != incomingSchema {
		return s, fmt.Errorf("the record %d of a look for review requests cannot be read", e.Seq)
	}
	return s, nil
}
