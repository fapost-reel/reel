package lead_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/secrets"
)

// sections keeps the section board as JSON at the end of the publisher's process files. Like the real one it refuses a
// second section, and a file in braces.
type sections struct{ pub *publisher }

func (s sections) file(commit string) (string, bool) {
	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	return s.pub.at(commit, process.ProjectPath)
}

func (s sections) Board(_ context.Context, _, commit string) (external.Setup, bool, error) {
	content, _ := s.file(commit)
	_, section, found := strings.Cut(content, "\nboard: ")
	if !found {
		return external.Setup{}, false, nil
	}
	var d external.DeclaredBoard
	if err := json.Unmarshal([]byte(section), &d); err != nil {
		return external.Setup{}, false, fmt.Errorf("%w: %w", external.ErrBoard, err)
	}
	setup, err := external.BuildBoard(d, []string{"qa"})
	return setup, err == nil, err
}

func (s sections) BoardFile(_ context.Context, _, commit string) (external.BoardFile, error) {
	content, had := s.file(commit)
	switch {
	case !had:
		return external.BoardFile{}, nil
	case strings.Contains(content, "stags"):
		return external.BoardFile{}, fmt.Errorf("%w: stags is no field", process.ErrInvalid)
	}
	return external.BoardFile{Content: []byte(content), Had: true, Outside: []string{"qa"}}, nil
}

func (s sections) WithBoard(file external.BoardFile, board external.DeclaredBoard) ([]byte, external.Setup, error) {
	setup, err := external.BuildBoard(board, file.Outside)
	if err != nil {
		return nil, setup, err
	}
	section, err := json.Marshal(board)
	switch {
	case err != nil:
		return nil, external.Setup{}, err
	case strings.Contains(string(file.Content), "\nboard: "):
		return nil, external.Setup{}, fmt.Errorf("%w: a board is described already", external.ErrBoard)
	case strings.HasPrefix(string(file.Content), "{"):
		return nil, external.Setup{}, &external.UnwrittenError{Section: "board: " + string(section)}
	}
	return slices.Concat(file.Content, []byte("\nboard: "), section, []byte("\n")), setup, nil
}

// youtrack is a tracker that is set up. Like the real one it knows a token's owner, keeps a short id unique, and may
// make a place and lose the answer.
type youtrack struct {
	mu     sync.Mutex
	owners map[string]external.Asker
	places map[string]external.TrackerPlace
	fields []external.StateField
	// calls are the requests with their address and whose token they had.
	calls []string
	// create is how the request to make a place ends, findErr how each search for one does; unnamed says that no maker is
	// named.
	create  func(asked external.TrackerPlace) (there *external.TrackerPlace, err error)
	findErr error
	unnamed bool
	// during is what happens while a request of that name is under way.
	during map[string]func()
}

func (y *youtrack) ask(ctx context.Context, name, address string, token []byte, about string) (external.Asker, error) {
	y.mu.Lock()
	as, known := y.owners[string(token)]
	y.calls = append(y.calls, strings.TrimSpace(name+" "+address+" "+as.Login+" "+about))
	during := y.during[name]
	y.mu.Unlock()
	if during != nil {
		during()
	}
	switch {
	case ctx.Err() != nil:
		return as, &external.TrackerError{Why: address + " did not answer in time", Left: true}
	case !known:
		return as, &external.TrackerError{Why: address + " does not take the token (HTTP 401)", Status: 401, Left: true}
	}
	return as, nil
}

func (y *youtrack) asked(name string) (n int) {
	y.mu.Lock()
	defer y.mu.Unlock()
	for _, call := range y.calls {
		if strings.HasPrefix(call, name+" ") {
			n++
		}
	}
	return n
}

func (y *youtrack) set(change func(*youtrack)) {
	y.mu.Lock()
	defer y.mu.Unlock()
	change(y)
}

func (y *youtrack) Who(ctx context.Context, address string, token []byte) (external.Asker, error) {
	return y.ask(ctx, "who", address, token, "")
}

func (y *youtrack) Places(ctx context.Context, address string, token []byte, search string) (out []external.TrackerPlace, more bool, err error) {
	if _, err := y.ask(ctx, "places", address, token, search); err != nil {
		return nil, false, err
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	for _, p := range y.places {
		out = append(out, p)
	}
	return out, false, nil
}

func (y *youtrack) Fields(ctx context.Context, address string, token []byte, place string) ([]external.StateField, error) {
	_, err := y.ask(ctx, "fields", address, token, place)
	return y.fields, err
}

func (y *youtrack) Check(d external.PlaceDraft) error {
	if d.Name == "" || d.Short == "" || strings.ToUpper(d.Short) != d.Short {
		return errors.New("a short id is capital letters")
	}
	return nil
}

func (y *youtrack) Create(ctx context.Context, address string, token []byte, d external.PlaceDraft) (external.TrackerPlace, error) {
	as, err := y.ask(ctx, "create", address, token, d.Short+" "+d.Name+" "+d.Template+" for "+d.Leader)
	if err != nil {
		return external.TrackerPlace{}, err
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if _, taken := y.places[d.Short]; taken {
		return external.TrackerPlace{}, &external.TrackerError{Why: "the short id is taken (HTTP 400)", Status: 400, Left: true}
	}
	made := &external.TrackerPlace{ID: "0-7", Name: d.Name, Short: d.Short, By: as.ID}
	if y.create != nil {
		made, err = y.create(*made)
	}
	if made != nil {
		y.places[d.Short] = *made
	}
	if err != nil {
		return external.TrackerPlace{}, err
	}
	return *made, nil
}

func (y *youtrack) Find(ctx context.Context, address string, token []byte, short string) (external.TrackerPlace, bool, error) {
	if _, err := y.ask(ctx, "find", address, token, short); err != nil {
		return external.TrackerPlace{}, false, err
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.findErr != nil {
		return external.TrackerPlace{}, false, y.findErr
	}
	p, found := y.places[short]
	if y.unnamed {
		p.By = ""
	}
	return p, found, nil
}

func (y *youtrack) Try(ctx context.Context, what external.Setup, token []byte, issue string) (string, error) {
	_, err := y.ask(ctx, "try", what.HTTP.Address, token, issue+" "+what.Read.Column)
	return "In Progress", err
}

func (y *youtrack) Section(d external.SectionDraft) (external.DeclaredBoard, error) {
	if strings.Contains(d.Field, "]") {
		return external.DeclaredBoard{}, errors.New("the field cannot be written")
	}
	out := external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: d.Address, Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/me"}, Name: "login"}},
		Columns: d.Columns, Policy: d.Policy, Moves: d.Moves,
	}
	out.Read.Get, out.Read.Column = "/issues/{issue}", d.Field
	out.Move.Post, out.Move.Body = "/issues/{issue}", map[string]any{d.Field: "{column}"}
	return out, nil
}

// settingUp is a world with no board, whose person has a tracker.
type settingUp struct {
	boarded
	pub *publisher
	yt  *youtrack
}

const (
	processFile = "schema: 1\nstages:\n  qa: {signal: person}\n"
	// landed is the default branch once the section is on it.
	landed = "1111111111111111111111111111111111111111"
)

func newSettingUp(t *testing.T) settingUp {
	t.Helper()
	b := boarded{world: newWorld(t), board: &tracker{cards: map[string]string{"BOOK-1": "Open", "BOOK-2": "Open"}}, mcp: &tracker{}, bases: &bases{commit: base}}
	b.tasks.Pattern = `BOOK-[0-9]+`
	b.over = &overHTTP{tracker: b.board, keys: &vault{held: map[secrets.Name]string{}}, owners: map[string]string{tokenOlena: "olena", tokenTaras: "taras"}}
	s := settingUp{b, newPublisher(), &youtrack{places: map[string]external.TrackerPlace{}, during: map[string]func(){},
		owners: map[string]external.Asker{tokenOlena: {ID: "1-7", Login: "olena"}, tokenTaras: {ID: "1-8", Login: "taras"}}}}
	s.pub.files[base] = teamFile
	s.pub.docs[base] = map[string]string{process.ProjectPath: processFile}
	s.pub.merge = s.outbox.merge
	return s
}

func (s settingUp) setting() *lead.Leader {
	l := s.boarding()
	l.Publisher, l.BoardSource, l.BoardSetup = s.pub, sections{s.pub}, s.yt
	l.Outbox = headOfTheChange{s.outbox, nil}
	return l
}

func (s settingUp) tokened() settingUp {
	s.t.Helper()
	s.must(s.setting().SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenOlena)))
	s.yt.set(func(y *youtrack) { y.calls = nil })
	return s
}

func (s settingUp) runs(d time.Duration) {
	s.t.Helper()
	stop := run(s.world, s.setting())
	time.Sleep(d)
	synctest.Wait()
	stop()
}

func section() external.SectionDraft {
	return external.SectionDraft{Address: tracked, Field: "State", Columns: []string{"Open", "Doing", "Review", "Done"}, Policy: external.Forward,
		Moves: external.BoardMoves{Started: "Doing", Opened: "Review", Merged: "Done"}}
}

// send is what a person does: looks at what would be sent and presses the one button.
func (s settingUp) send(d external.SectionDraft) (nodes.FileChange, error) {
	l := s.setting()
	shown, err := l.PreviewBoard(s.ctx, s.in(), d)
	if err != nil {
		return nodes.FileChange{}, err
	}
	return l.SendBoard(s.ctx, s.project, d, shown.Digest)
}

func (s settingUp) sets() (out []nodes.FileChange) {
	s.t.Helper()
	s.read(func(tx nodes.Tx) (err error) { out, err = tx.FileChanges(s.project, nodes.BoardText); return err })
	return out
}

func (s settingUp) place() nodes.TrackerPlace { return s.placeAt(root) }

func (s settingUp) placeAt(folder string) (place nodes.TrackerPlace) {
	s.t.Helper()
	s.read(func(tx nodes.Tx) (err error) { place, err = nodes.PlaceOf(tx, folder); return err })
	return place
}

func (s settingUp) in() lead.BoardAt { return lead.BoardAt{Project: s.project} }

// lands puts a text of the process file on the default branch.
func (s settingUp) lands(text string) {
	s.pub.mu.Lock()
	s.pub.docs[landed], s.pub.files[landed] = map[string]string{process.ProjectPath: text}, teamFile
	s.pub.mu.Unlock()
	s.bases.mu.Lock()
	defer s.bases.mu.Unlock()
	s.bases.commit = landed
}

func bookshelf() external.PlaceDraft {
	return external.PlaceDraft{Name: "Bookshelf", Short: "BOOK", Template: "scrum"}
}

// AC-05, AC-06: one press sends what was shown and is the yes to it. No card moves until the default branch holds that
// very text, and then those of what happened since the press do.
func TestABoardIsAllowedWithTheSendingAndMovesNothingBeforeTheMerge(t *testing.T) {
	for name, c := range map[string]struct {
		change func(text string) string
		column string
	}{
		"as it was sent":              {func(text string) string { return text }, "Review"},
		"changed in the pull request": {func(text string) string { return strings.Replace(text, `"policy":"forward"`, `"policy":"free"`, 1) }, "Open"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSettingUp(t).tokened()
				s.reach(reach.PullRequest)
				s.opened("BOOK-2-old")
				l := s.setting()
				shown, err := l.PreviewBoard(s.ctx, s.in(), section())
				s.must(err)
				if shown.Old != processFile || !strings.HasPrefix(shown.New, processFile) || shown.Created || shown.Level != reach.PullRequest || shown.Setup.HTTP.Address != tracked {
					t.Fatalf("%+v", shown)
				}
				if len(s.sets()) != 0 || s.now().BoardDigest != "" {
					t.Fatal("looking recorded something")
				}
				sent, err := l.SendBoard(s.ctx, s.project, section(), shown.Digest)
				s.must(err)
				if s.now().BoardDigest != shown.Setup.Digest || sent.Text != shown.New || sent.Kind != nodes.BoardText || !strings.HasPrefix(sent.Branch, "task/board-") {
					t.Fatalf("%+v, allowed %q", sent, s.now().BoardDigest)
				}
				s.opened("BOOK-1-new")
				s.runs(time.Hour)
				if got := s.sets()[0]; got.State != nodes.ChangeOpened || !slices.Equal(s.pub.steps(), []string{"push", "open"}) {
					t.Fatalf("%s %q, %q", got.State, got.Reason, s.pub.steps())
				}
				if pull := s.pub.opened[0]; pull.Title != "Move the cards of the team's board" || !strings.Contains(pull.Body, tracked) || !strings.Contains(pull.Body, "Review") || strings.Contains(pull.Body, "olena") {
					t.Errorf("%+v", pull)
				}
				if s.board.asked("move") != 0 || s.board.asked("read") != 0 {
					t.Fatalf("before the merge: %v", s.board.calls)
				}
				s.lands(c.change(sent.Text))
				s.runs(time.Hour)
				s.at("BOOK-1", c.column)
				s.at("BOOK-2", "Open")
			})
		})
	}
}

// A second setup ends the first yes, and the cards of what happened before the second press stay where they are.
func TestASecondSetupStartsTheCountAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSettingUp(t).tokened()
		s.reach(reach.PullRequest)
		first, err := s.send(section())
		s.must(err)
		if _, err := s.send(section()); !errors.Is(err, nodes.ErrRefused) || len(s.sets()) != 1 {
			t.Fatalf("while the first is under way: %v", err)
		}
		s.runs(time.Minute)
		s.opened("BOOK-1-a")
		second := section()
		second.Policy = external.Free
		again, err := s.send(second)
		s.must(err)
		s.opened("BOOK-2-b")
		s.lands(first.Text)
		s.runs(time.Hour)
		if s.board.asked("move") != 0 {
			t.Errorf("the first text moves cards: %v", s.board.calls)
		}
		s.lands(again.Text)
		s.runs(25 * time.Hour)
		s.at("BOOK-1", "Open")
		s.at("BOOK-2", "Review")
	})
}

// A section that is taken out of the file again is set up again: the text that Reel merged long ago is not in the way.
func TestABoardIsSetUpAgainAfterItWasTakenOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSettingUp(t).tokened()
		s.reach(reach.Merge)
		s.outbox.state = forge.State{Passed: 1}
		_, err := s.send(section())
		s.must(err)
		s.runs(time.Hour)
		if got := s.sets()[0]; got.State != nodes.ChangeMerged {
			t.Fatalf("%s %q", got.State, got.Reason)
		}
		s.lands(processFile)
		if _, err := s.send(section()); err != nil {
			t.Error(err)
		}
	})
}

// The names of the columns are the tracker's: in the text of the pull request they call nobody and close nothing.
func TestTheColumnsOfAPullRequestCallNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSettingUp(t).tokened()
		s.reach(reach.PullRequest)
		draft := section()
		draft.Columns = append(draft.Columns, "Fixes #12", "Ask @ops", "a` @ops `b")
		_, err := s.send(draft)
		s.must(err)
		s.runs(time.Hour)
		if want := "`" + tracked + "`. The columns, in their order: `Open`, `Doing`, `Review`, `Done`, `Fixes #12`, `Ask @ops`, `a' @ops 'b`.\n"; !strings.HasSuffix(s.pub.opened[0].Body, want) {
			t.Errorf("%q", s.pub.opened[0].Body)
		}
	})
}

// closing is a publisher during whose work the page is closed.
type closing struct {
	*publisher
	closed func()
}

func (c closing) Build(ctx context.Context, root string, commit nodes.Commit) (string, error) {
	defer c.closed()
	return c.publisher.Build(ctx, root, commit)
}

// One press is the sending and the yes to it, though the page is closed meanwhile.
func TestABoardIsSentThoughThePageIsClosed(t *testing.T) {
	s := newSettingUp(t).tokened()
	l := s.setting()
	page, closed := context.WithCancel(s.ctx)
	l.Publisher, l.Engine.Store = closing{s.pub, closed}, &full{Store: s.store}
	shown, err := l.PreviewBoard(page, s.in(), section())
	s.must(err)
	if _, err := l.SendBoard(page, s.project, section(), shown.Digest); err != nil || len(s.sets()) != 1 || s.now().BoardDigest != shown.Setup.Digest {
		t.Errorf("%v, %+v, allowed %q", err, s.sets(), s.now().BoardDigest)
	}
}

// AC-05: the file has to be the one the person saw, when it is sent and when it is merged.
func TestOnlyTheProcessFileThatWasSeenIsSentAndMerged(t *testing.T) {
	s := newSettingUp(t).tokened()
	l := s.setting()
	shown, err := l.PreviewBoard(s.ctx, s.in(), section())
	s.must(err)
	other := section()
	other.Policy = external.Free
	if _, err := l.SendBoard(s.ctx, s.project, other, shown.Digest); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("another choice than the one shown: %v", err)
	}
	s.lands(processFile + "max_attempts: 2\n")
	if _, err := l.SendBoard(s.ctx, s.project, section(), shown.Digest); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("another file than the one shown: %v", err)
	}
	if len(s.sets()) != 0 || s.now().BoardDigest != "" || len(s.pub.built) != 0 {
		t.Errorf("%+v, allowed %q", s.sets(), s.now().BoardDigest)
	}
	for name, c := range map[string]struct {
		text, team string
		state      nodes.ChangeState
		says       string
	}{
		"the same":               {processFile, teamFile, nodes.ChangeMerged, ""},
		"another line":           {processFile + "max_attempts: 2\n", teamFile, nodes.ChangeOpened, "has changed on the default branch since you saw it"},
		"a board of a colleague": {processFile + "\nboard: {}\n", teamFile, nodes.ChangeOpened, "has changed on the default branch since you saw it"},
		"a file that is broken":  {"stags: 1\n", teamFile, nodes.ChangeOpened, "has changed on the default branch since you saw it"},
		"a rule of the team":     {processFile, teamFile + "hooks.ship: [a.sh]\n", nodes.ChangeOpened, "hooks.ship"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSettingUp(t).tokened()
				s.reach(reach.Merge)
				s.outbox.state = forge.State{Pending: 1}
				_, err := s.send(section())
				s.must(err)
				s.runs(time.Minute)
				s.lands(c.text)
				s.pub.files[landed] = c.team
				s.outbox.set(func(o *outbox) { o.state = forge.State{Passed: 1} })
				s.runs(time.Hour)
				if got := s.sets()[0]; got.State != c.state || !strings.Contains(got.Reason, c.says) || (len(s.merges()) != 0) != (c.state == nodes.ChangeMerged) {
					t.Errorf("%s %q, merged %q", got.State, got.Reason, s.merges())
				}
			})
		})
	}
}

// The section goes as far as the project's level, and past no rule of the team.
func TestABoardKeepsToTheRulesAndTheLevel(t *testing.T) {
	for level, want := range map[reach.Level]struct {
		steps []string
		state nodes.ChangeState
	}{
		reach.Commit:      {[]string{"keep"}, nodes.ChangeKept},
		reach.Branch:      {[]string{"push"}, nodes.ChangePushed},
		reach.PullRequest: {[]string{"push", "open"}, nodes.ChangeOpened},
		reach.Merge:       {[]string{"push", "open"}, nodes.ChangeMerged},
	} {
		t.Run(string(level), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSettingUp(t).tokened()
				s.reach(level)
				s.outbox.state = forge.State{Passed: 1}
				_, err := s.send(section())
				s.must(err)
				s.runs(time.Hour)
				if got := s.sets()[0]; got.State != want.state || !slices.Equal(s.pub.steps(), want.steps) {
					t.Errorf("%s %q, %q", got.State, got.Reason, s.pub.steps())
				}
			})
		})
	}
	for _, c := range []struct {
		team, says string
		always     bool
	}{
		{"git.flow: staging\n", "git.flow", true},
		{"hooks.ship: [a.sh]\n", "hooks.ship", false},
		{"forge: none\n", "forge: none", false},
		{"git.base_branch: develop\n", "develop", false},
	} {
		for _, level := range []reach.Level{reach.PullRequest, reach.Merge, reach.Commit, reach.Branch} {
			s := newSettingUp(t).tokened()
			s.pub.files[base] = c.team
			s.reach(level)
			allowed := !c.always && (level == reach.Commit || level == reach.Branch)
			_, start := s.setting().StartBoard(s.ctx, s.in())
			_, made := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf())
			_, sent := s.send(section())
			for name, err := range map[string]error{"begun": start, "made": made, "sent": sent} {
				if allowed && err != nil || !allowed && (!errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says)) {
					t.Errorf("%s at %s, %s: %v", c.says, level, name, err)
				}
			}
			// What cannot be sent has no project made for it.
			if there := s.yt.asked("create"); (there == 1) != allowed {
				t.Errorf("%s at %s: %d places made", c.says, level, there)
			}
		}
	}
}

// No place is made for a section that could not be sent then.
func TestNoPlaceIsMadeForASectionThatCannotBeSent(t *testing.T) {
	for name, c := range map[string]struct {
		file, says string
		change     func(s settingUp)
	}{
		"a file in braces":          {file: "{schema: 1}\n", says: "cannot add the section"},
		"a file that stops a run":   {file: "stags: 1\n", says: "stags"},
		"a board that is described": {file: processFile + "\nboard: {}\n", says: "already"},
		"one that is under way": {file: processFile, says: "under way", change: func(s settingUp) {
			_, err := s.send(section())
			s.must(err)
		}},
		"no default branch": {file: processFile, says: "no network", change: func(s settingUp) { s.bases.err = errors.New("no network") }},
		// A commit stands on the branch of this clone, and the cards follow that of the forge.
		"a commit, and the forge has a board": {file: processFile, says: "already", change: func(s settingUp) {
			s.reach(reach.Commit)
			s.lands(processFile + "\nboard: {}\n")
		}},
		"a commit, and the forge does not answer": {file: processFile, says: "no network", change: func(s settingUp) {
			s.reach(reach.Commit)
			s.bases.err = errors.New("no network")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSettingUp(t).tokened()
			s.pub.docs[base][process.ProjectPath] = c.file
			if c.change != nil {
				c.change(s)
			}
			s.yt.set(func(y *youtrack) { y.calls = nil })
			_, start := s.setting().StartBoard(s.ctx, s.in())
			_, made := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf())
			for what, err := range map[string]error{"begun": start, "made": made} {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("%s: %v", what, err)
				}
			}
			if len(s.yt.calls) != 0 || s.place() != (nodes.TrackerPlace{}) {
				t.Errorf("%q, %+v", s.yt.calls, s.place())
			}
		})
	}
	s := newSettingUp(t)
	s.reach(reach.PullRequest)
	start, err := s.setting().StartBoard(s.ctx, s.in())
	if err != nil || !slices.Equal(start.Stages, []string{"qa"}) || start.Level != reach.PullRequest {
		t.Errorf("%+v %v", start, err)
	}
	if _, err := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "token") {
		t.Errorf("without a token: %v", err)
	}
	if _, err := s.tokened().setting().CreatePlace(s.ctx, s.in(), tracked, external.PlaceDraft{Name: "B", Short: "book"}); !errors.Is(err, nodes.ErrRefused) || len(s.yt.calls) != 0 {
		t.Errorf("a draft that cannot be asked for: %v %q", err, s.yt.calls)
	}
}

var (
	noWay   = &external.TrackerError{Why: "there is no connection to the tracker"}
	lost    = &external.TrackerError{Why: "the tracker did not answer in time", Left: true}
	fell    = &external.TrackerError{Why: "the tracker failed (HTTP 502)", Status: 502, Left: true}
	slow    = &external.TrackerError{Why: "the tracker waited too long (HTTP 408)", Status: 408, Left: true}
	refused = &external.TrackerError{Why: "the right Create Project is missing (HTTP 403)", Status: 403, Left: true}
)

// AC-03: a place is asked for once, and what became of it is told by the tracker or by the person, never guessed.
func TestAPlaceIsMadeByOneRequest(t *testing.T) {
	is := func(p external.TrackerPlace) *external.TrackerPlace { return &p }
	for name, c := range map[string]struct {
		create  func(p external.TrackerPlace) (*external.TrackerPlace, error)
		change  func(y *youtrack)
		state   nodes.PlaceState
		says    string
		unnamed bool
	}{
		"answered":                 {state: nodes.PlaceMade},
		"never sent":               {create: func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, noWay }, says: "no connection"},
		"refused":                  {create: func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, refused }, says: "Create Project"},
		"lost, and it is there":    {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) { return is(p), lost }, state: nodes.PlaceMade},
		"failed, and it is there":  {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) { return is(p), fell }, state: nodes.PlaceMade},
		"refused, and it is there": {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) { return is(p), refused }, state: nodes.PlaceMade},
		"lost":                     {create: func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, lost }, state: nodes.PlaceAsked, says: "shows no project BOOK"},
		"failed":                   {create: func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, fell }, state: nodes.PlaceAsked, says: "shows no project BOOK"},
		"given up by the tracker":  {create: func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, slow }, state: nodes.PlaceAsked, says: "shows no project BOOK"},
		"lost, and nobody answers": {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) { return is(p), lost },
			change: func(y *youtrack) { y.during["create"] = func() { y.set(func(y *youtrack) { y.findErr = lost }) } }, state: nodes.PlaceAsked, says: "did not answer"},
		"lost, and nobody says who made it": {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) { return is(p), lost },
			change: func(y *youtrack) { y.unnamed = true }, state: nodes.PlaceAsked, says: "does not say who made it", unnamed: true},
		"another took the id": {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) {
			p.Name = "Bookkeeping"
			return is(p), lost
		}, says: "not as Reel asked for it"},
		"another made one of that name": {create: func(p external.TrackerPlace) (*external.TrackerPlace, error) {
			p.By = "1-8"
			return is(p), lost
		}, says: "not as Reel asked for it"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSettingUp(t).tokened()
			s.yt.set(func(y *youtrack) {
				y.create = c.create
				if c.change != nil {
					c.change(y)
				}
			})
			end, err := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf())
			s.must(err)
			got := s.place()
			if end.TrackerPlace != got || got.State != c.state || !strings.Contains(end.Why, c.says) || (c.says == "") != (end.Why == "") || end.Unnamed != c.unnamed {
				t.Fatalf("%+v, kept %+v", end, got)
			}
			if got.State != "" && (got.Short != "BOOK" || got.Name != "Bookshelf" || got.Template != "scrum" || got.By != "1-7" || got.Login != "olena" || got.Address != tracked || (got.ID == "0-7") != (got.State == nodes.PlaceMade)) {
				t.Errorf("%+v", got)
			}
			if !slices.Contains(s.yt.calls, "create "+tracked+" olena BOOK Bookshelf scrum for 1-7") {
				t.Errorf("%q", s.yt.calls)
			}
			// Pressed again, by a second tab for one.
			_, err = s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf())
			if made := s.yt.asked("create"); c.state != "" && (made != 1 || !errors.Is(err, nodes.ErrRefused)) {
				t.Errorf("%d requests to make one, %v", made, err)
			}
		})
	}

	// An id that is taken before anything is asked for leaves no record.
	s := newSettingUp(t).tokened()
	s.yt.places["BOOK"] = external.TrackerPlace{ID: "0-1", Name: "Bookshelf", Short: "BOOK", By: "1-7"}
	if _, err := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "BOOK is taken") {
		t.Errorf("%v", err)
	}
	if s.yt.asked("create") != 0 || s.place() != (nodes.TrackerPlace{}) || len(s.events("", "place.")) != 0 {
		t.Errorf("%q, %+v", s.yt.calls, s.place())
	}
}

// What was asked for before Reel ended, or was lost, is settled by a look and by the person. The maker is the one it was
// asked for as, whoever the token is of by then.
func TestAPlaceThatWasAskedForIsSettled(t *testing.T) {
	ours := external.TrackerPlace{ID: "0-7", Name: "Bookshelf", Short: "BOOK", By: "1-7"}
	theirs, nobodys := ours, ours
	theirs.By, nobodys.By = "1-8", ""
	for name, c := range map[string]struct {
		there  *external.TrackerPlace
		change func(s settingUp)
		word   lead.PlaceWord
		state  nodes.PlaceState
		says   string
	}{
		"looked for and there":             {there: &ours, word: lead.PlaceLook, state: nodes.PlaceMade},
		"looked for and not there":         {word: lead.PlaceLook, state: nodes.PlaceAsked, says: "shows no project BOOK"},
		"said not to be there, and is not": {word: lead.PlaceAbsent, says: "BOOK was not made"},
		"said not to be there, and is":     {there: &ours, word: lead.PlaceAbsent, state: nodes.PlaceMade},
		"nobody says who made it":          {there: &nobodys, word: lead.PlaceLook, state: nodes.PlaceAsked, says: "does not say who made it"},
		"not there, and nobody says who":   {there: &nobodys, word: lead.PlaceAbsent, state: nodes.PlaceAsked, says: "does not say who made it"},
		"the person knows it":              {there: &nobodys, word: lead.PlaceMine, state: nodes.PlaceMade},
		"the person does not know it":      {there: &nobodys, word: lead.PlaceTheirs, says: "BOOK is another's"},
		"said to be theirs, and is not":    {there: &theirs, word: lead.PlaceMine, says: "not as Reel asked for it"},
		"a token of another by now": {there: &ours, word: lead.PlaceLook, state: nodes.PlaceMade, change: func(s settingUp) {
			s.must(s.setting().SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenTaras)))
		}},
		"made by the one whose token it is by now": {there: &theirs, word: lead.PlaceLook, says: "not as Reel asked for it", change: func(s settingUp) {
			s.must(s.setting().SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenTaras)))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSettingUp(t).tokened()
			s.must(s.engine(s.store).AskPlace(s.ctx, root, nodes.TrackerPlace{Address: tracked, Name: "Bookshelf", Short: "BOOK", By: "1-7", Login: "olena"}))
			if c.there != nil {
				s.yt.places["BOOK"] = *c.there
			}
			if c.change != nil {
				c.change(s)
			}
			end, err := s.setting().SettlePlace(s.ctx, s.in(), "BOOK", c.word)
			s.must(err)
			if got := s.place(); got.State != c.state || end.TrackerPlace != got || !strings.Contains(end.Why, c.says) || (c.says == "") != (end.Why == "") || s.yt.asked("create") != 0 {
				t.Errorf("%+v, kept %+v", end, got)
			}
			if c.state == "" && c.there == nil {
				if _, err := s.setting().CreatePlace(s.ctx, s.in(), tracked, bookshelf()); err != nil {
					t.Errorf("asked for again: %v", err)
				}
			}
		})
	}

	s := newSettingUp(t).tokened()
	if _, err := s.setting().SettlePlace(s.ctx, s.in(), "BOOK", lead.PlaceLook); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("nothing is asked for: %v", err)
	}
	s.must(s.engine(s.store).AskPlace(s.ctx, root, nodes.TrackerPlace{Address: tracked, Name: "Bookshelf", Short: "BOOK", By: "1-7", Login: "olena"}))
	if _, err := s.setting().SettlePlace(s.ctx, s.in(), "SHELF", lead.PlaceTheirs); !errors.Is(err, nodes.ErrRefused) || s.place().State != nodes.PlaceAsked {
		t.Errorf("a page that is old: %v", err)
	}
	s.must(s.setting().RemoveTracker(s.ctx, tracked))
	for _, word := range []lead.PlaceWord{lead.PlaceLook, lead.PlaceAbsent, lead.PlaceMine} {
		if _, err := s.setting().SettlePlace(s.ctx, s.in(), "BOOK", word); !errors.Is(err, nodes.ErrRefused) || s.place().State != nodes.PlaceAsked {
			t.Errorf("without a token: %v, %+v", err, s.place())
		}
	}
}

// What was pressed goes on to its end though the page is closed. Meanwhile it is known to whoever would stop Reel or
// take the project away, and when its end cannot be written it stays asked for.
func TestAPlaceIsMadeThoughThePageIsClosed(t *testing.T) {
	s := newSettingUp(t).tokened()
	l := s.setting()
	page, closed := context.WithCancel(s.ctx)
	var inside []nodes.Work
	s.yt.during["create"] = func() { closed(); inside = s.inTheWay(l.Engine) }
	if _, err := l.CreatePlace(page, s.in(), tracked, bookshelf()); err != nil || s.place().State != nodes.PlaceMade {
		t.Errorf("%v, %+v", err, s.place())
	}
	if len(inside) != 1 || inside[0].Kind != nodes.WorkPlace || inside[0].Project != s.project {
		t.Errorf("under way: %+v", inside)
	}

	s = newSettingUp(t).tokened()
	l = s.setting()
	store := &full{Store: s.store}
	l.Engine.Store = store
	s.yt.during["create"] = func() { store.full.Store(true) }
	if _, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf()); err == nil || s.place().State != nodes.PlaceAsked {
		t.Errorf("%v, %+v", err, s.place())
	}
	// What cannot be written down beforehand is not asked for.
	s = newSettingUp(t).tokened()
	l = s.setting()
	store = &full{Store: s.store}
	l.Engine.Store = store
	s.yt.during["find"] = func() { store.full.Store(true) }
	if _, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf()); err == nil || s.yt.asked("find") != 1 || s.yt.asked("create") != 0 {
		t.Errorf("%v, %q", err, s.yt.calls)
	}

	s = newSettingUp(t).tokened()
	l = s.setting()
	s.shut(l.Engine)
	if _, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf()); !errors.Is(err, nodes.ErrShut) || s.yt.asked("create") != 0 {
		t.Errorf("while Reel waits to be changed: %v", err)
	}
}

// AC-04: a token typed in a setup goes to the address that was typed with it and to no other. It is kept once the
// tracker said whose it is, and is seen in the list of the machine though no project uses it.
func TestATokenOfASetupGoesToTheAddressThatWasTyped(t *testing.T) {
	s := newSettingUp(t)
	l := s.setting()
	for address, token := range map[string]string{tracked + "/": tokenOlena, "http://team.youtrack.cloud": tokenOlena, "team.youtrack.cloud": tokenOlena, tracked: "two words"} {
		if err := l.SaveSetupTracker(s.ctx, s.in(), address, []byte(token)); !errors.Is(err, nodes.ErrRefused) || strings.Contains(err.Error(), token) || len(s.yt.calls) != 0 {
			t.Errorf("%s: %v, %q", address, err, s.yt.calls)
		}
	}
	if err := l.SaveSetupTracker(s.ctx, s.in(), tracked, []byte("aB3xyz-nobody-0123")); !errors.Is(err, nodes.ErrRefused) || strings.Contains(err.Error(), "aB3xyz") || len(s.trackers()) != 0 {
		t.Errorf("a token of nobody: %v, %+v", err, s.trackers())
	}
	s.must(l.SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenOlena)))
	if got := s.trackers(); s.over.keys.has(tracked) != tokenOlena || !slices.Equal(got, []nodes.TrackerToken{{Address: tracked, As: "olena"}}) {
		t.Errorf("%q, %+v", s.over.keys.has(tracked), got)
	}
	s.yt.calls = nil
	_, _, err := l.BoardPlaces(s.ctx, "https://elsewhere.example.com", "")
	if !errors.Is(err, nodes.ErrRefused) || len(s.yt.calls) != 0 {
		t.Errorf("another address: %v, %q", err, s.yt.calls)
	}
	if _, _, err := l.BoardPlaces(s.ctx, tracked, "book"); err != nil || !slices.Equal(s.yt.calls, []string{"places " + tracked + " olena book"}) {
		t.Errorf("%v, %q", err, s.yt.calls)
	}

	// An address that came with the project's file is not one a person typed: its text needs a yes first.
	s.lands(processFile + "\nboard: {}\n")
	s.yt.calls = nil
	if err := l.SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenTaras)); !errors.Is(err, nodes.ErrRefused) || len(s.yt.calls) != 0 || s.over.keys.has(tracked) != tokenOlena {
		t.Errorf("%v, %q", err, s.yt.calls)
	}

	// A Reel that keeps no tokens of trackers sets nothing up.
	next := s.setting()
	next.Tracker, next.BoardSetup = nil, nil
	_, start := next.StartBoard(s.ctx, s.in())
	_, preview := next.PreviewBoard(s.ctx, s.in(), section())
	_, sent := next.SendBoard(s.ctx, s.project, section(), "")
	_, made := next.CreatePlace(s.ctx, s.in(), tracked, bookshelf())
	_, settled := next.SettlePlace(s.ctx, s.in(), "BOOK", lead.PlaceLook)
	_, _, places := next.BoardPlaces(s.ctx, tracked, "")
	_, fields := next.BoardFields(s.ctx, tracked, "0-7")
	_, tried := next.TryBoard(s.ctx, section(), "BOOK-1")
	for name, err := range map[string]error{"start": start, "preview": preview, "send": sent, "create": made, "settle": settled, "places": places, "fields": fields, "try": tried,
		"token": next.SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenOlena))} {
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "stable Reel") {
			t.Errorf("%s by a Reel that keeps no tokens: %v", name, err)
		}
	}
}

// Before a place is made or taken it is said whether Reel would know its issues, and which line is missing.
func TestNumbersThatReelWouldNotKnowAreSaid(t *testing.T) {
	for pattern, says := range map[string]string{
		`BOOK-[0-9]+`:      "",
		`(FP|BOOK)-[0-9]+`: "",
		`FP-[0-9]+`:        "task.issue_pattern is FP-[0-9]+",
		"":                 "has no task.issue_pattern",
	} {
		s := newSettingUp(t)
		s.tasks.Pattern = pattern
		got, err := s.setting().NumbersFit(s.ctx, s.in(), "BOOK")
		if err != nil || !strings.Contains(got, says) || (says == "") != (got == "") || got != "" && !strings.Contains(got, "BOOK-[0-9]+") {
			t.Errorf("%q: %q %v", pattern, got, err)
		}
	}
}

// The columns are asked of the tracker, and a card is read as the section would, whatever is still to be chosen.
func TestASectionIsTriedBeforeItIsSent(t *testing.T) {
	s := newSettingUp(t).tokened()
	s.yt.fields = []external.StateField{{Name: "State", Columns: []external.StateColumn{{Name: "Open"}}}}
	if got, err := s.setting().BoardFields(s.ctx, tracked, "0-7"); err != nil || len(got) != 1 || got[0].Name != "State" {
		t.Errorf("%+v %v", got, err)
	}
	draft := section()
	draft.Moves, draft.Policy = external.BoardMoves{}, ""
	s.yt.calls = nil
	if got, err := s.setting().TryBoard(s.ctx, draft, "BOOK-1"); err != nil || got != "In Progress" || !slices.Equal(s.yt.calls, []string{"try " + tracked + " olena BOOK-1 State"}) {
		t.Errorf("%q %v, %q", got, err, s.yt.calls)
	}
	draft.Columns = nil
	if _, err := s.setting().TryBoard(s.ctx, draft, "BOOK-1"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("no columns: %v", err)
	}
	draft = section()
	draft.Field = "St]ate"
	if _, err := s.setting().PreviewBoard(s.ctx, s.in(), draft); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a field that cannot be written: %v", err)
	}
	draft = section()
	draft.Moves.Started = "Nowhere"
	if _, err := s.setting().PreviewBoard(s.ctx, s.in(), draft); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "Nowhere") {
		t.Errorf("a column that is not listed: %v", err)
	}
}

// plannedFolder plans the connection of a folder. Like the real one it adds the section to the process file of the
// folder's own commit, and says in the plan why it cannot.
type plannedFolder struct {
	attach.Folder
	sections sections
	branch   attach.BranchState
	// begins says that the folder has no config, so that the plan writes one.
	begins bool
	// shorts are the ids that a plan was asked for with.
	shorts []string
}

func (f *plannedFolder) Branch(context.Context, string) (attach.Branch, error) {
	return attach.Branch{State: f.branch, On: "main"}, nil
}

func (f *plannedFolder) Propose(ctx context.Context, folder string, with *attach.Tracker) (attach.Proposal, error) {
	f.shorts = append(f.shorts, with.Short)
	p := attach.Proposal{Base: base, Plan: attach.Plan{Bare: f.begins}}
	file, err := f.sections.BoardFile(ctx, folder, base)
	added := attach.AddedBoard{Old: file.Content, Had: file.Had, Pattern: f.begins}
	if err == nil {
		added.New, added.Setup, err = f.sections.WithBoard(file, with.Board)
	}
	if err != nil {
		p.NoBoard = err
		return p, nil
	}
	p.Board = &added
	return p, nil
}

// settingFolder is a world with a folder that is no project and is about to be connected.
type settingFolder struct {
	settingUp
	folder string
	plans  *plannedFolder
	forge  *connectorFake
}

func newSettingFolder(t *testing.T) settingFolder {
	s := newSettingUp(t)
	return settingFolder{s, nodes.RealFolder(t.TempDir()), &plannedFolder{sections: sections{s.pub}, branch: attach.BranchNone}, &connectorFake{pushed: map[string]string{}}}
}

func (s settingFolder) in() lead.BoardAt { return lead.BoardAt{Folder: s.folder, Account: "ada"} }

func (s settingFolder) setting() *lead.Leader {
	l := s.settingUp.setting()
	l.Folder, l.Connector = s.plans, s.forge
	return l
}

// AC-05, AC-04: nothing is made in a tracker, and no token is kept, for a folder that could not be connected with the
// section. The forge is asked, and not only the folder: the cards follow its default branch.
func TestNothingIsMadeForAFolderThatCannotBeConnected(t *testing.T) {
	describes := processFile + "\nboard: {}\n"
	for name, c := range map[string]struct {
		says   string
		change func(s settingFolder)
	}{
		"no origin":                   {"origin", func(s settingFolder) { s.pub.origin = false }},
		"connected on the forge":      {"git pull", func(s settingFolder) { s.forge.attached = true }},
		"a board on the forge":        {"git pull", func(s settingFolder) { s.lands(describes) }},
		"a board that cannot be read": {"git pull", func(s settingFolder) { s.lands(processFile + "\nboard: [\n") }},
		"a board in the folder":       {"already", func(s settingFolder) { s.lands(processFile); s.pub.docs[base][process.ProjectPath] = describes }},
		// A pull would change nothing there.
		"a board in both":               {"a board is described already", func(s settingFolder) { s.lands(describes); s.pub.docs[base][process.ProjectPath] = describes }},
		"a file in braces":              {"cannot add the section", func(s settingFolder) { s.pub.docs[base][process.ProjectPath] = "{schema: 1}\n" }},
		"a file that stops the runs":    {"stags", func(s settingFolder) { s.pub.docs[base][process.ProjectPath] = "stags: 1\n" }},
		"no pull requests in the team":  {"forge: none", func(s settingFolder) { s.pub.files[base] = "forge: none\n" }},
		"scripts before a pull request": {"hooks.ship", func(s settingFolder) { s.pub.files[base] = "hooks.ship: [a.sh]\n" }},
		"the branch is made":            {attach.AttachBranch, func(s settingFolder) { s.plans.branch = attach.BranchWaits }},
		"no network":                    {"no network", func(s settingFolder) { s.bases.err = errors.New("no network") }},
		"a project of the list": {"settings", func(s settingFolder) {
			_, err := s.engine(s.store).AddProject(s.ctx, s.folder)
			s.must(err)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSettingFolder(t)
			c.change(s)
			l := s.setting()
			_, start := l.StartBoard(s.ctx, s.in())
			token := l.SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenOlena))
			if len(s.yt.calls) != 0 || len(s.trackers()) != 0 {
				t.Errorf("the token was sent or kept: %q, %+v", s.yt.calls, s.trackers())
			}
			s = newSettingFolder(t)
			s.settingUp.tokened()
			c.change(s)
			l = s.setting()
			_, made := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf())
			for what, err := range map[string]error{"begun": start, "token": token, "made": made} {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("%s: %v", what, err)
				}
				// The section of a try is nothing for a person to copy.
				if e := (*external.UnwrittenError)(nil); errors.As(err, &e) {
					t.Errorf("%s offers a section of nobody's", what)
				}
			}
			if len(s.yt.calls) != 0 || s.placeAt(s.folder) != (nodes.TrackerPlace{}) {
				t.Errorf("%q, %+v", s.yt.calls, s.placeAt(s.folder))
			}
			if release, err := l.HoldFolder(s.folder); err != nil {
				t.Errorf("the folder stays held: %v", err)
			} else {
				release()
			}
		})
	}

	s := newSettingFolder(t)
	l := s.setting()
	start, err := l.StartBoard(s.ctx, s.in())
	if err != nil || !slices.Equal(start.Stages, []string{"qa"}) {
		t.Errorf("%+v %v", start, err)
	}
	s.must(l.SaveSetupTracker(s.ctx, s.in(), tracked, []byte(tokenOlena)))
	end, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf())
	s.must(err)
	if got := s.placeAt(s.folder); end.State != nodes.PlaceMade || got != end.TrackerPlace || s.place() != (nodes.TrackerPlace{}) {
		t.Errorf("%+v, kept %+v, at the project %+v", end, got, s.place())
	}
	shown, err := l.PreviewBoard(s.ctx, s.in(), section())
	s.must(err)
	if shown.Old != processFile || !strings.HasPrefix(shown.New, processFile) || shown.Created || shown.Setup.HTTP.Address != tracked {
		t.Errorf("%+v", shown)
	}
	bad := section()
	bad.Moves.Started = "Nowhere"
	if _, err := l.PreviewBoard(s.ctx, s.in(), bad); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "Nowhere") {
		t.Errorf("a column that is not listed: %v", err)
	}
	with, err := l.ChosenTracker(section(), "BOOK")
	if err != nil || with.Short != "BOOK" || with.Board.HTTP == nil || with.Board.HTTP.Address != tracked {
		t.Errorf("%+v %v", with, err)
	}
}

// The folder is held from the first question until the answer is written down, so that nobody connects, forgets or adds
// it meanwhile, and nothing is asked for while somebody does.
func TestAFolderIsHeldWhileAPlaceIsMadeForIt(t *testing.T) {
	s := newSettingFolder(t)
	s.settingUp.tokened()
	l := s.setting()
	release, err := l.HoldFolder(s.folder)
	s.must(err)
	if _, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "Something is being done with this folder") {
		t.Errorf("made while the folder is held: %v", err)
	}
	if _, err := l.SettlePlace(s.ctx, s.in(), "BOOK", lead.PlaceLook); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "Something is being done with this folder") {
		t.Errorf("settled while the folder is held: %v", err)
	}
	if len(s.yt.calls) != 0 {
		t.Errorf("%q", s.yt.calls)
	}
	release()

	held := map[string]bool{}
	taken := func(at string) func() {
		return func() {
			release, err := l.HoldFolder(s.folder)
			if held[at] = err != nil; err == nil {
				release()
			}
		}
	}
	s.bases.during = taken("the forge")
	for _, call := range []string{"who", "find", "create"} {
		s.yt.during[call] = taken(call)
	}
	// The answer is lost: the folder is free, and it is asked before a second place is made.
	s.yt.create = func(external.TrackerPlace) (*external.TrackerPlace, error) { return nil, lost }
	end, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf())
	s.must(err)
	for _, at := range []string{"the forge", "who", "find", "create"} {
		if !held[at] {
			t.Errorf("the folder is free while %s is asked", at)
		}
	}
	if end.State != nodes.PlaceAsked || s.placeAt(s.folder).State != nodes.PlaceAsked {
		t.Errorf("%+v", end)
	}
	if taken("after")(); held["after"] {
		t.Error("the folder stays held")
	}
	if _, err := l.CreatePlace(s.ctx, s.in(), tracked, bookshelf()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "settle that first") || s.yt.asked("create") != 1 {
		t.Errorf("%v, %q", err, s.yt.calls)
	}
	end, err = l.SettlePlace(s.ctx, s.in(), "BOOK", lead.PlaceAbsent)
	s.must(err)
	if end.State != "" || s.placeAt(s.folder) != (nodes.TrackerPlace{}) {
		t.Errorf("%+v, kept %+v", end, s.placeAt(s.folder))
	}
}

// Where the connection itself begins the config, it names the issues there, and nobody is told to add that line.
func TestNoLineIsAdvisedThatReelWrites(t *testing.T) {
	s := newSettingFolder(t)
	s.tasks.Pattern, s.plans.begins = "", true
	if got, err := s.setting().NumbersFit(s.ctx, s.in(), "BOOK"); err != nil || got != "" || !slices.Equal(s.plans.shorts, []string{"BOOK"}) {
		t.Errorf("%q %v, planned with %q", got, err, s.plans.shorts)
	}
	s.pub.docs[base][process.ProjectPath] = "stags: 1\n"
	if got, err := s.setting().NumbersFit(s.ctx, s.in(), "BOOK"); err != nil || !strings.Contains(got, "stags") {
		t.Errorf("a plan with no board: %q %v", got, err)
	}
	s = newSettingFolder(t)
	s.tasks.Pattern = "FP-[0-9]+"
	if got, err := s.setting().NumbersFit(s.ctx, s.in(), "BOOK"); err != nil || !strings.Contains(got, "task.issue_pattern is FP-[0-9]+") {
		t.Errorf("a config of the project's: %q %v", got, err)
	}
}
