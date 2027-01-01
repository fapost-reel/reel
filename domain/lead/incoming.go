package lead

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

// The pull requests that wait for the person's review are looked for on the forge and in the channel of the team, on a
// loop of its own that sends nothing. Neither source waits for the other. What is remembered between two looks is in
// memory alone: after a restart all of it is read once more, and only what changed is written.

const (
	// requestsEvery is how often a project is looked at.
	requestsEvery = 5 * time.Minute
	// requestAgain is after how long the reviews of a pull request that shows no change are read all the same.
	requestAgain = time.Hour
	// channelBack is how far back the channel is read at first, and channelPages how many pages one look reads.
	channelBack  = 7 * 24 * time.Hour
	channelPages = 5
)

// requestsLook is what is remembered of one project.
type requestsLook struct {
	next time.Time
	// seen is each pull request as it was when its reviews were read, by its address.
	seen map[string]seenPull
	// channel names the channel that was read until heard, by the clock of its service.
	channel string
	heard   time.Time
	// named are the addresses in the messages that name the person, until their pull requests are read.
	named map[string]external.Mention
}

type seenPull struct {
	mark string
	at   time.Time
}

// lookingForRequests looks at every connected project at once and then every requestsEvery, until ctx ends.
func (l *Leader) lookingForRequests(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.WatchPoll, 30*time.Second))
	defer ticker.Stop()
	looks := map[string]*requestsLook{}
	for ctx.Err() == nil {
		var projects []nodes.Project
		err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { projects, err = tx.Projects(); return err })
		if err != nil && ctx.Err() == nil {
			l.log().Error("the projects cannot be read", "error", err)
		}
		if before := len(looks); err == nil {
			maps.DeleteFunc(looks, func(id string, _ *requestsLook) bool {
				return !slices.ContainsFunc(projects, func(p nodes.Project) bool { return p.ID == id })
			})
			if len(looks) < before {
				// What stood in the records of a folder that is gone, another of the repository takes over now.
				for _, look := range looks {
					clear(look.seen)
				}
			}
		}
		for _, p := range projects {
			if looks[p.ID] == nil {
				looks[p.ID] = &requestsLook{seen: map[string]seenPull{}, named: map[string]external.Mention{}}
			}
			look, now := looks[p.ID], l.Engine.Now()
			if p.Tampered != "" || p.Trust.Allows() != nil || ctx.Err() != nil || now.Before(look.next) {
				continue
			}
			look.next = now.Add(requestsEvery)
			err := l.hearNames(ctx, p, look)
			if err == nil {
				err = l.lookForRequests(ctx, p, look)
			}
			// One that was disconnected meanwhile takes nothing any more.
			if err != nil && ctx.Err() == nil && !errors.Is(err, nodes.ErrNotFound) {
				l.log().Error("the requests for a review could not be read or written", "project", p.ID, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// hearNames reads what was written in the channel since the last look, and remembers the addresses of the messages that
// name the person. With no channel or no token there is nothing to read, and nothing is said of it. It fails only when
// the records do.
func (l *Leader) hearNames(ctx context.Context, p nodes.Project, look *requestsLook) error {
	if !l.speaks() || l.ChannelSource == nil || l.Bases == nil {
		return nil
	}
	source := external.IncomingSource{Kind: external.SourceChannel}
	// The time from now on is no silence of it, neither said nor counted.
	left := func() error {
		live := context.WithoutCancel(ctx)
		return errors.Join(l.Engine.Heard(live, requestsSilence(p, source.Kind)), l.Engine.IncomingLeft(live, p.ID, source.Kind))
	}
	if _, err := l.Keys.SavedAt(ctx, secrets.Slack); errors.Is(err, secrets.ErrMissing) {
		return left()
	}
	// To learn that a project names no channel, as most do not, its branch is not fetched: that would make a copy of
	// every connected repository.
	section, found, err := l.sectionHere(ctx, p)
	if found {
		section, found, err = l.sectionOf(ctx, p)
	}
	if !found && err == nil {
		return left()
	} else if !found {
		return nil
	}
	var cut time.Time
	// A forge that is silent leaves the section as it was fetched last.
	if section.ID != "" {
		err = l.asPerson(ctx, func(token []byte) error {
			place, at, err := l.Channel.Place(ctx, token, section.ID)
			if err != nil {
				return err
			}
			source.Name = strings.Join([]string{place.Workspace, place.Channel, place.Person}, " ")
			from := look.heard
			if look.channel != source.Name {
				from = at.Add(-channelBack)
			}
			if cut, err = l.readNames(ctx, token, place, from, at.Add(lookBefore), look.named); err == nil {
				look.channel, look.heard = source.Name, at.Add(-lookBefore)
			}
			return err
		})
	}
	var fault external.ChannelFault
	lasts := errors.Is(err, external.ErrChannel) || errors.As(err, &fault) && fault.Lasts
	if err := l.noteSource(ctx, p, source, err, lasts); err != nil || cut.IsZero() {
		return err
	}
	source.Why = fmt.Sprintf("more than %d messages came between two looks: those before %s were not read", channelPages*200, cut.UTC().Format("2 Jan 15:04 UTC"))
	return l.Engine.IncomingUnread(context.WithoutCancel(ctx), p.ID, source)
}

// readNames reads the channel from the newest message back. cut is the time of the oldest one it read, where there are
// older ones it did not.
func (l *Leader) readNames(ctx context.Context, token []byte, place external.ChannelPlace, from, to time.Time, named map[string]external.Mention) (cut time.Time, err error) {
	for range channelPages {
		read, more, err := l.Channel.Read(ctx, token, place, "", from, to)
		if err != nil {
			return time.Time{}, err
		}
		for _, m := range read {
			for _, address := range m.Asks {
				if was, known := named[address]; !known || m.At.Before(was.At) {
					named[address] = external.Mention{At: m.At, Link: m.Link}
				}
			}
			if m.At.Before(to) {
				to = m.At
			}
		}
		if !more || len(read) == 0 {
			return time.Time{}, nil
		}
	}
	return to, nil
}

// requestsSilence is what does not answer while a kind of source is not read.
func requestsSilence(p nodes.Project, kind string) string { return "requests " + kind + " " + p.ID }

// noteSource notes whether a source was read. A failure that goes by itself is said once it has lasted as long as
// readPatience, one that lasts at once.
func (l *Leader) noteSource(ctx context.Context, p nodes.Project, source external.IncomingSource, err error, lasts bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	live, silence := context.WithoutCancel(ctx), requestsSilence(p, source.Kind)
	if err == nil {
		return errors.Join(l.Engine.Heard(live, silence), l.Engine.IncomingRead(live, p.ID, source))
	}
	l.log().Debug("the requests for a review cannot be read", "project", p.ID, "source", source.Kind, "error", err)
	if !lasts {
		if long, err := l.Engine.Silent(live, silence, readPatience); err != nil || !long {
			return err
		}
	}
	source.Why = executors.FailureOf(err).Message
	return l.Engine.IncomingUnread(live, p.ID, source)
}

// lookForRequests asks the forge who is asked, and reads the reviews of each pull request that may have changed. Those
// that are known are asked about by their number: that a search does not find one says nothing.
func (l *Leader) lookForRequests(ctx context.Context, p nodes.Project, look *requestsLook) error {
	var known []external.KeptIncoming
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { known, err = nodes.IncomingToAsk(tx); return err }); err != nil {
		return err
	}
	addresses := slices.Sorted(maps.Keys(look.named))
	for _, k := range known {
		// What another account was asked is not this one's to read.
		if k.State != external.Done && (p.Account == "" || strings.EqualFold(k.As, p.Account)) {
			addresses = append(addresses, k.Pull)
		}
	}
	asking, cancel := context.WithTimeout(ctx, watchLook)
	defer cancel()
	found, err := l.Outbox.Asked(asking, p.Path, p.Account, addresses)
	source := external.IncomingSource{Kind: external.SourceForge}
	if err == nil {
		source.Name = external.ForgeSource(found.Repository.Host+"/"+found.Repository.Owner+"/"+found.Repository.Name, found.Account)
	}
	if noted := l.noteSource(ctx, p, source, err, err != nil && asking.Err() == nil && !passes(executors.FailureOf(err).Kind)); noted != nil || err != nil {
		return noted
	}
	// What leads to no pull request here is no request.
	maps.DeleteFunc(look.named, func(address string, _ external.Mention) bool {
		n, ours := found.Numbers[address]
		return !ours || !slices.ContainsFunc(found.Pulls, func(a forge.Asked) bool { return a.Number == n })
	})
	for _, pull := range found.Pulls {
		if err := l.lookAtRequest(ctx, p, look, found, pull, known); err != nil {
			return err
		}
	}
	return nil
}

// lookAtRequest reads one pull request and keeps what it asks of the person. It fails only when the records do: one
// that cannot be read holds none of the others.
func (l *Leader) lookAtRequest(ctx context.Context, p nodes.Project, look *requestsLook, found forge.Found, pull forge.Asked, known []external.KeptIncoming) error {
	in := external.Incoming{Pull: pull.URL, Number: pull.Number, Title: pull.Title, As: found.Account}
	// The first message that named the person counts, one of long ago by the record of it.
	unknown := false
	for _, k := range known {
		if k.Same(in) {
			in.Mention, unknown = k.Mention, k.State == ""
		}
	}
	named := false
	for address, m := range look.named {
		if found.Numbers[address] == pull.Number {
			named = true
			if in.Mention == nil || m.At.Before(in.Mention.At) {
				in.Mention = &m
			}
		}
	}
	now := l.Engine.Now()
	if seen := look.seen[pull.URL]; !named && seen.mark == pull.Mark && now.Sub(seen.at) < requestAgain {
		return nil
	}
	asking, cancel := context.WithTimeout(ctx, watchLook)
	defer cancel()
	reviews, err := l.Outbox.Reviews(asking, p.Path, found.Account, artifacts.PullRequestContent{URL: pull.URL, Number: pull.Number})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	live, silence, asked := context.WithoutCancel(ctx), "request "+p.ID+" "+pull.URL, true
	if err == nil {
		mention := in.Mention
		if in, asked = external.AskedOf(found.Account, reviews, mention); asked {
			in.Author = reviews.Author
		} else if unknown {
			// It could not be read before, and turns out to ask nothing.
			in, asked = external.Incoming{As: found.Account, Author: reviews.Author, State: external.Done}, true
		}
		in.Pull, in.Number, in.Title = pull.URL, pull.Number, pull.Title
		if err := l.Engine.Heard(live, silence); err != nil {
			return err
		}
	} else {
		why := executors.FailureOf(err)
		if asking.Err() != nil || passes(why.Kind) {
			// The next look tries it again.
			if long, err := l.Engine.Silent(live, silence, readPatience); err != nil || !long {
				return err
			}
		}
		in.Unread = why.Message
	}
	if asked {
		if err := l.Engine.RecordIncoming(live, p.ID, in); err != nil {
			return err
		}
	}
	look.seen[pull.URL] = seenPull{pull.Mark, now}
	maps.DeleteFunc(look.named, func(address string, _ external.Mention) bool { return found.Numbers[address] == pull.Number })
	return nil
}
