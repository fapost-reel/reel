package lead

import (
	"context"
	"errors"
	"fmt"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

// The tokens of trackers that are asked over HTTP: one for each address, which a person types on the page.

var errNoTrackers = fmt.Errorf("%w: the tokens of trackers stay with the stable Reel, so this one moves no cards over HTTP", nodes.ErrRefused)

// KeepsTrackers says why this Reel keeps no tokens of trackers, nil when it does.
func (l *Leader) KeepsTrackers() error {
	if l.Tracker == nil || l.Keeper == nil || l.Keys == nil {
		return errNoTrackers
	}
	return nil
}

// allowedTracker is the tracker of the text the person allowed, as the default branch describes it now.
func (l *Leader) allowedTracker(ctx context.Context, project string) (external.Setup, error) {
	if err := l.Engine.Trusted(ctx, project, ""); err != nil {
		return external.Setup{}, err
	}
	now, err := l.ReadBoard(ctx, project)
	if err != nil {
		return external.Setup{}, err
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(project); return err }); err != nil {
		return external.Setup{}, err
	}
	switch {
	case p.BoardDigest == "" || now.Setup.Digest != p.BoardDigest:
		return external.Setup{}, fmt.Errorf("%w: the board of the default branch is not the one you allowed; read it again", nodes.ErrRefused)
	case now.Problem != "":
		return external.Setup{}, fmt.Errorf("%w: %s", nodes.ErrRefused, now.Problem)
	case now.Setup.HTTP == nil:
		return external.Setup{}, fmt.Errorf("%w: this board takes no token", nodes.ErrRefused)
	}
	return now.Setup, nil
}

// SaveTracker keeps the person's token for the tracker of the board the digest names, once the tracker has said whose
// it is. One for the same address is replaced, for every project that uses it.
func (l *Leader) SaveTracker(ctx context.Context, project, digest string, value []byte) error {
	if err := l.KeepsTrackers(); err != nil {
		return err
	}
	if err := secrets.CheckTracker(value); err != nil {
		return refusedBy(err)
	}
	l.trackerTokens.Lock()
	defer l.trackerTokens.Unlock()
	setup, err := l.allowedTracker(ctx, project)
	if err != nil {
		return err
	}
	if setup.Digest != digest {
		return fmt.Errorf("%w: the board has changed since it was shown, so the token was not used; read it again", nodes.ErrRefused)
	}
	if from := setup.HTTP.Auth.From; from != "" {
		return fmt.Errorf("%w: %s holds the token of this board: none is typed for it", nodes.ErrRefused, from)
	}
	as, err := l.Tracker.Who(ctx, setup, value)
	if err != nil {
		return refusedBy(err)
	}
	return l.keepTracker(ctx, setup.HTTP.Address, as, value)
}

// keepTracker writes the token, which the tracker at the address said is that person's. The caller holds trackerTokens.
func (l *Leader) keepTracker(ctx context.Context, address, as string, value []byte) error {
	// The address first and with no name, so that no token is kept unseen or under the name of another; the name last.
	ctx = context.WithoutCancel(ctx)
	if err := l.Engine.KeepTracker(ctx, address, ""); err != nil {
		return err
	}
	// What the Keychain says may hold the token.
	if l.Keeper.Save(ctx, secrets.Tracker(address), value) != nil {
		return fmt.Errorf("%w: the Keychain did not take the token; it may be locked: unlock it and save the token again", nodes.ErrRefused)
	}
	l.newTracker.Store(true)
	return l.Engine.KeepTracker(ctx, address, as)
}

// RemoveTracker takes the token for the address out of the Keychain. In the tracker it stays good until the person
// takes it back there.
func (l *Leader) RemoveTracker(ctx context.Context, address string) error {
	if err := l.KeepsTrackers(); err != nil {
		return err
	}
	l.trackerTokens.Lock()
	defer l.trackerTokens.Unlock()
	ctx = context.WithoutCancel(ctx)
	if l.Keeper.Remove(ctx, secrets.Tracker(address)) != nil {
		return fmt.Errorf("%w: the token may still be in the Keychain; it may be locked: unlock it and remove the token again", nodes.ErrRefused)
	}
	return l.Engine.DropTracker(ctx, address)
}

// AskTracker asks the tracker of a project whose the kept token is. Without one the error is secrets.ErrMissing.
func (l *Leader) AskTracker(ctx context.Context, project string) (as string, err error) {
	if err := l.KeepsTrackers(); err != nil {
		return "", err
	}
	setup, err := l.allowedTracker(ctx, project)
	if err != nil {
		return "", err
	}
	if setup.HTTP.Auth.From != "" {
		return l.askLent(ctx, setup)
	}
	token, err := l.trackerToken(ctx, setup.HTTP.Address)
	if err != nil {
		return "", err
	}
	defer clear(token)
	if as, err = l.Tracker.Who(ctx, setup, token); err != nil {
		return "", refusedBy(err)
	}
	return as, nil
}

// askLent is AskTracker for a board whose token a program holds. The module of its tracker says what the token lacks.
func (l *Leader) askLent(ctx context.Context, setup external.Setup) (as string, err error) {
	from := setup.HTTP.Auth.From
	token, err := l.Tracker.Lend(ctx, from, setup.HTTP.Address, setup.Account)
	if err != nil {
		return "", refusedBy(err)
	}
	defer clear(token)
	if a, known := l.holding(from); known {
		var who external.Asker
		who, err = a.Who(ctx, external.TrackerAt{Address: setup.HTTP.Address, Token: token})
		as = who.Login
	} else {
		as, err = l.Tracker.Who(ctx, setup, token)
	}
	if err != nil {
		return "", refusedBy(err)
	}
	// It may have got a right since the cards were read last.
	l.newTracker.Store(true)
	return as, nil
}

// holding is the tracker whose token the program holds. The text of a section has no other name of it.
func (l *Leader) holding(program string) (a asking, known bool) {
	for _, c := range l.BoardSetup {
		if words := c.Words(forge.Repository{}); words.Program == program {
			return asking{Connector: c, words: words}, true
		}
	}
	return asking{}, false
}

// BoardEffect is what a move of a board does besides moving the card, in the words of its tracker, "" for nothing and
// where Reel cannot tell. It belongs with every section a person is shown to say yes to.
func (l *Leader) BoardEffect(setup external.Setup) string {
	if setup.HTTP == nil || setup.HTTP.Auth.From == "" {
		return ""
	}
	a, _ := l.holding(setup.HTTP.Auth.From)
	return a.words.Effect
}

// trackerToken is the kept token of the address, for the caller to clear. Without one the error is secrets.ErrMissing.
func (l *Leader) trackerToken(ctx context.Context, address string) ([]byte, error) {
	token, err := l.Keys.Read(ctx, secrets.Tracker(address))
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return nil, secrets.ErrMissing
	case err != nil:
		return nil, fmt.Errorf("%w: the Keychain did not give the token; it may be locked", nodes.ErrRefused)
	}
	return token, nil
}
