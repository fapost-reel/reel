package settings

import (
	"context"
	"errors"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// A board is set up on the page in steps, each of which asks for the next one. All but the token and the last press
// answer in JSON: a tracker may take its time, and a visit would hold the page's refreshes until then.

// BoardSetup sets up a board for a project whose default branch describes none, or for a folder that is about to be
// connected; lead.Leader does.
type BoardSetup interface {
	// StartBoard fails with a *runs.ChooseAccount where the person has to say first who the forge is asked as.
	StartBoard(ctx context.Context, at lead.BoardAt) (lead.BoardStart, error)
	SaveSetupTracker(ctx context.Context, at lead.BoardAt, address string, value []byte) error
	// SetupAccount is whose the token is that a program holds for the tracker.
	SetupAccount(ctx context.Context, at lead.BoardAt) (as string, err error)
	BoardPlaces(ctx context.Context, at lead.BoardAt, address, search string) (places []external.TrackerPlace, more bool, err error)
	BoardFields(ctx context.Context, at lead.BoardAt, address, place string) ([]external.StateField, error)
	NumbersFit(ctx context.Context, at lead.BoardAt, short string) (string, error)
	CreatePlace(ctx context.Context, at lead.BoardAt, address string, draft external.PlaceDraft) (lead.PlaceEnd, error)
	SettlePlace(ctx context.Context, at lead.BoardAt, named string, word lead.PlaceWord) (lead.PlaceEnd, error)
	TryBoard(ctx context.Context, at lead.BoardAt, draft external.SectionDraft, issue string) (column string, err error)
	PreviewBoard(ctx context.Context, at lead.BoardAt, draft external.SectionDraft) (lead.BoardPreview, error)
	// ChosenTracker is what a person chose for a folder, as its connection takes it.
	ChosenTracker(ctx context.Context, at lead.BoardAt, draft external.SectionDraft, short string) (attach.Tracker, error)
	SendBoard(ctx context.Context, at lead.BoardAt, draft external.SectionDraft, digest string) (nodes.FileChange, error)
}

// setupStart is what the page begins with. Reason is why no section can be sent from here, and ByHand that the file
// alone is why: then the steps still make a section for the person to put there.
type setupStart struct {
	Reason string        `json:"reason"`
	ByHand bool          `json:"byHand"`
	Stages []string      `json:"stages"`
	Level  reach.Level   `json:"level"`
	Place  *PlaceShown   `json:"place"`
	Kept   []keptTracker `json:"kept"`
	// Trackers are those there are for the repository, each with the words the page says of it.
	Trackers []trackerWords `json:"trackers"`
	// Accounts are the logins to choose from before a folder's setup begins, of the forge called Service.
	Accounts []string `json:"accounts"`
	Service  string   `json:"service"`
}

// trackerWords are external.TrackerWords under the names of the page.
type trackerWords struct {
	Kind      string                   `json:"kind"`
	Title     string                   `json:"title"`
	Name      string                   `json:"name"`
	Host      string                   `json:"-"`
	Address   string                   `json:"address"`
	Example   string                   `json:"example"`
	Program   string                   `json:"program"`
	Rights    string                   `json:"rights"`
	Noun      string                   `json:"noun"`
	None      string                   `json:"none"`
	Site      string                   `json:"site"`
	Short     string                   `json:"short"`
	ShortForm string                   `json:"shortForm"`
	ShortSays string                   `json:"shortSays"`
	Templates []external.PlaceTemplate `json:"templates"`
	Templated string                   `json:"templated"`
	Where     string                   `json:"where"`
	Issues    string                   `json:"issues"`
	Fieldless string                   `json:"fieldless"`
	Columns   string                   `json:"columns"`
	Effect    string                   `json:"effect"`
}

// PlaceShown is a project of the tracker that Reel made or asked for, as the page takes it. Named is what a person knows
// it by, and what their word on it goes back with.
type PlaceShown struct {
	State   nodes.PlaceState `json:"state"`
	Kind    string           `json:"kind"`
	Named   string           `json:"named"`
	Page    string           `json:"page"`
	Owner   string           `json:"owner"`
	Address string           `json:"address"`
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Short   string           `json:"short"`
	Login   string           `json:"login"`
}

// ShowPlace is nil for none.
func ShowPlace(p nodes.TrackerPlace) *PlaceShown {
	if p.State == "" {
		return nil
	}
	return &PlaceShown{State: p.State, Kind: p.Kind, Named: p.Named(), Page: p.Page, Owner: p.Owner, Address: p.Address, ID: p.ID, Name: p.Name, Short: p.Short, Login: p.Login}
}

// at is where the board of the request is set up, the project of its address or the folder its query names, and in which
// tracker.
func (h *Handler) at(r *web.Request) (lead.BoardAt, error) {
	query := r.URL.Query()
	if project := r.PathValue("project"); project != "" {
		return lead.BoardAt{Project: project, Kind: query.Get("kind")}, h.known(r, project)
	}
	folder, err := h.Folder(r, query.Get("path"))
	return lead.BoardAt{Folder: folder, Account: query.Get("account"), Kind: query.Get("kind")}, err
}

// setup is the answer to one step: ask fills it in. Its error goes to the page in words, that of a project Reel does
// not know apart.
func (h *Handler) setup(r *web.Request, out any, failed *string, ask func(at lead.BoardAt) error) *web.Response {
	at, err := h.at(r)
	if err != nil && at.Project != "" {
		return frame.Fail(err)
	}
	if h.Boards == nil {
		*failed = h.noBoards()
		return web.JSON(out)
	}
	if err == nil {
		err = ask(at)
	}
	if err != nil {
		*failed = plain(err)
	}
	return web.JSON(out)
}

// StartBoard answers what a setup begins with.
func (h *Handler) StartBoard(r *web.Request) *web.Response {
	out := setupStart{Stages: []string{}, Kept: []keptTracker{}, Trackers: []trackerWords{}, Accounts: []string{}}
	return h.setup(r, &out, &out.Reason, func(at lead.BoardAt) error {
		var place nodes.TrackerPlace
		if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
			folder := at.Folder
			if folder == "" {
				p, err := tx.Project(at.Project)
				if err != nil {
					return err
				}
				folder = p.Path
			}
			place, err = nodes.PlaceOf(tx, folder)
			return err
		}); err != nil {
			return err
		}
		out.Place = ShowPlace(place)
		start, err := h.Boards.StartBoard(r, at)
		if choose := (*runs.ChooseAccount)(nil); at.Folder != "" && errors.As(err, &choose) && len(choose.Logins) > 0 {
			out.Accounts, out.Service = choose.Logins, choose.Service
			return nil
		}
		out.Stages, out.Level = append(out.Stages, start.Stages...), start.Level
		if unwritten := (*external.UnwrittenError)(nil); err != nil && !errors.As(err, &unwritten) {
			return err
		}
		out.ByHand = err != nil
		for _, t := range start.Trackers {
			out.Trackers = append(out.Trackers, trackerWords(t))
		}
		kept, failed := h.trackers(r)
		if failed != nil {
			return failed
		}
		out.Kept = kept
		return err
	})
}

// SaveSetupTracker keeps the token for the address a person typed. Its field is named password, as that of the bot.
func (h *Handler) SaveSetupTracker(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Address  string `json:"address"`
		Password string `json:"password"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	return h.keep(form.Password, func(value []byte) error {
		at, err := h.at(r)
		if err != nil {
			return err
		}
		return h.Boards.SaveSetupTracker(r, at, form.Address, value)
	})
}

// BoardAccount answers whose the token is that a program holds for the tracker, or what it lacks.
func (h *Handler) BoardAccount(r *web.Request) *web.Response {
	var out struct {
		As    string `json:"as"`
		Error string `json:"error"`
	}
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) (err error) {
		out.As, err = h.Boards.SetupAccount(r, at)
		return err
	})
}

type listedPlace struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Short string `json:"short"`
	Page  string `json:"page"`
}

// BoardPlaces answers the projects of a tracker a person may choose from.
func (h *Handler) BoardPlaces(r *web.Request) *web.Response {
	out := struct {
		Places []listedPlace `json:"places"`
		More   bool          `json:"more"`
		Error  string        `json:"error"`
	}{Places: []listedPlace{}}
	query := r.URL.Query()
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) error {
		places, more, err := h.Boards.BoardPlaces(r, at, query.Get("address"), query.Get("search"))
		for _, p := range places {
			out.Places = append(out.Places, listedPlace{ID: p.ID, Name: p.Name, Short: p.Short, Page: p.Page})
		}
		out.More = more
		return err
	})
}

type listedField struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Columns []listedColumn `json:"columns"`
	// Unfit are the values Reel cannot name a column by.
	Unfit []string `json:"unfit"`
}

type listedColumn struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Resolved bool   `json:"resolved"`
}

// BoardFields answers the state fields of a project of the tracker.
func (h *Handler) BoardFields(r *web.Request) *web.Response {
	out := struct {
		Fields []listedField `json:"fields"`
		Error  string        `json:"error"`
	}{Fields: []listedField{}}
	query := r.URL.Query()
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) error {
		fields, err := h.Boards.BoardFields(r, at, query.Get("address"), query.Get("place"))
		for _, f := range fields {
			one := listedField{ID: f.ID, Name: f.Name, Columns: []listedColumn{}, Unfit: append([]string{}, f.Unfit...)}
			for _, c := range f.Columns {
				one.Columns = append(one.Columns, listedColumn{ID: c.ID, Name: c.Name, Resolved: c.Resolved})
			}
			out.Fields = append(out.Fields, one)
		}
		return err
	})
}

// NumbersFit answers why Reel would not know the issues of a project of the tracker, "" where it would.
func (h *Handler) NumbersFit(r *web.Request) *web.Response {
	var out struct {
		Says string `json:"says"`
	}
	return h.setup(r, &out, &out.Says, func(at lead.BoardAt) (err error) {
		out.Says, err = h.Boards.NumbersFit(r, at, r.URL.Query().Get("short"))
		return err
	})
}

// placeEnd is how the making of a project stands. Error says that nothing was asked for, Why what there is to say
// else, and Unnamed that the person has to say whether the project that is there is theirs.
type placeEnd struct {
	Place   *PlaceShown `json:"place"`
	Unnamed bool        `json:"unnamed"`
	Why     string      `json:"why"`
	Error   string      `json:"error"`
}

func (p *placeEnd) of(end lead.PlaceEnd, err error) error {
	p.Place, p.Unnamed = ShowPlace(end.TrackerPlace), end.Unnamed
	if end.Why != "" {
		p.Why = plain(errors.New(end.Why))
	}
	return err
}

// CreatePlace makes a project in the tracker by one request.
func (h *Handler) CreatePlace(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Address  string `json:"address"`
		Name     string `json:"name"`
		Short    string `json:"short"`
		Template string `json:"template"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	var out placeEnd
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) error {
		return out.of(h.Boards.CreatePlace(r, at, form.Address, external.PlaceDraft{Name: form.Name, Short: form.Short, Template: form.Template}))
	})
}

// SettlePlace takes a person's word on a project that is not known to be made.
func (h *Handler) SettlePlace(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Named string         `json:"named"`
		Word  lead.PlaceWord `json:"word"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	var out placeEnd
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) error {
		return out.of(h.Boards.SettlePlace(r, at, form.Named, form.Word))
	})
}

// SectionForm is what a person chose for the section. Issue is one to try it on, Digest that of what was shown.
type SectionForm struct {
	Address string   `json:"address"`
	Place   string   `json:"place"`
	Page    string   `json:"page"`
	Field   string   `json:"field"`
	Columns []string `json:"columns"`
	// IDs are those of the columns, by their names, where the tracker gives any.
	IDs    map[string]string `json:"ids"`
	Policy string            `json:"policy"`
	Moves  []boardMove       `json:"moves"`
	Issue  string            `json:"issue"`
	Digest string            `json:"digest"`
}

// Draft is the form as the leader takes it.
func (f SectionForm) Draft() external.SectionDraft {
	out := external.SectionDraft{Address: f.Address, Place: f.Place, Page: f.Page, Field: f.Field, Columns: f.Columns, IDs: f.IDs, Policy: external.Policy(f.Policy)}
	for _, m := range f.Moves {
		switch m.Event {
		case "started":
			out.Moves.Started = m.Column
		case "opened":
			out.Moves.Opened = m.Column
		case "merged":
			out.Moves.Merged = m.Column
		case "waiting", "ended":
			if out.Moves.Stages == nil {
				out.Moves.Stages = map[string]external.StageMoves{}
			}
			stage := out.Moves.Stages[m.Stage]
			if m.Event == "waiting" {
				stage.Waiting = m.Column
			} else {
				stage.Ended = m.Column
			}
			out.Moves.Stages[m.Stage] = stage
		}
	}
	return out
}

// TryBoard answers where the card of an issue stands, as the section would read it.
func (h *Handler) TryBoard(r *web.Request) *web.Response {
	form, err := r.Bind[SectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	var out struct {
		Column string `json:"column"`
		Error  string `json:"error"`
	}
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) (err error) {
		out.Column, err = h.Boards.TryBoard(r, at, form.Draft(), form.Issue)
		return err
	})
}

// sectionPreview is what a press would send and allow. Board is the section as it is read back.
type sectionPreview struct {
	Old     string      `json:"old"`
	New     string      `json:"new"`
	Created bool        `json:"created"`
	Digest  string      `json:"digest"`
	Level   reach.Level `json:"level"`
	Board   BoardShown  `json:"board"`
}

// PreviewBoard answers what the choices would send. Section is the text for a person to put into a file that Reel
// cannot add it to.
func (h *Handler) PreviewBoard(r *web.Request) *web.Response {
	form, err := r.Bind[SectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	var out struct {
		Preview *sectionPreview `json:"preview"`
		Section string          `json:"section"`
		Error   string          `json:"error"`
	}
	return h.setup(r, &out, &out.Error, func(at lead.BoardAt) error {
		got, err := h.Boards.PreviewBoard(r, at, form.Draft())
		if unwritten := (*external.UnwrittenError)(nil); errors.As(err, &unwritten) {
			out.Section = unwritten.Section
		}
		if err != nil {
			return err
		}
		shown := &sectionPreview{Old: got.Old, New: got.New, Created: got.Created, Digest: got.Digest, Level: got.Level, Board: BoardShown{Found: true}}
		if err := shown.Board.Show(got.Setup, h.Boards); err != nil {
			return err
		}
		out.Preview = shown
		return nil
	})
}

// SendBoard is a person's yes to the section that was shown: it is sent, and its text allowed. A file that is another
// by now comes back under "changed", and anything else under "board".
func (h *Handler) SendBoard(r *web.Request) *web.Response {
	form, err := r.Bind[SectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	at, err := h.at(r)
	if err != nil {
		return frame.Fail(err)
	}
	if h.Boards == nil {
		return web.Invalid("board", h.noBoards())
	}
	switch _, err := h.Boards.SendBoard(r, at, form.Draft(), form.Digest); {
	case errors.Is(err, nodes.ErrFileChanged):
		return web.Invalid("changed", "The file has changed since.")
	case err != nil:
		return web.Invalid("board", plain(err))
	}
	return web.Back()
}
