// Package connect is the page that connects a folder to Reel.
package connect

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/internal/foldergit"
)

type Handler struct {
	Acts *acts.Acts
	// Home is the person's home directory.
	Home string
	// NoAgents says why no agent can be started, "" where one can.
	NoAgents string
	// Words are those of the forge of a checkout's origin; nil where none is asked.
	Words func(ctx context.Context, root string) forge.Words
	// Boards makes the section of a board that a person chose; nil where Reel moves no cards.
	Boards settings.Boards
	Log    *slog.Logger
}

// Each bounds a request over all, in place of the framework's 30 s. A commit has its own in acts.
const (
	lookWithin = time.Minute
	sendWithin = 10 * time.Minute
)

// The states of a folder that the branch's own do not name.
const (
	statePlan    = "plan"
	stateRefused = "refused"
	stateTrust   = "trust"
)

type question struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	What string `json:"what"`
	// Was is how Jig installed the file, "" with Unknown where that is not known here.
	Was     string `json:"was"`
	Now     string `json:"now"`
	Unknown bool   `json:"unknown"`
}

// gone is a folder whose files are taken away, with how many, or one file, with none.
type gone struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

type commit struct {
	Hash  string `json:"hash"`
	Title string `json:"title"`
}

type plan struct {
	Jig       string     `json:"jig"`
	Base      string     `json:"base"`
	On        string     `json:"on"`
	Branch    string     `json:"branch"`
	Digest    string     `json:"digest"`
	Questions []question `json:"questions"`
	Goes      []gone     `json:"goes"`
	// Cleared are the files that stay with Jig's hooks taken out of them.
	Cleared     []string `json:"cleared"`
	Comes       []string `json:"comes"`
	Notes       []string `json:"notes"`
	Mentions    []string `json:"mentions"`
	OpenTasks   []string `json:"openTasks"`
	Uncommitted int      `json:"uncommitted"`
	Unpushed    []commit `json:"unpushed"`
	OwnHooks    bool     `json:"ownHooks"`
	// Where the folder never had Jig: a yes is asked for every file of the commit, so each is given whole.
	Bare     bool      `json:"bare"`
	Added    []added   `json:"added"`
	Changed  []changed `json:"changed"`
	Profiles []profile `json:"profiles"`
	Kept     []string  `json:"kept"`
	// Blank are the shared documents the commit adds, which an agent may write.
	Blank []string `json:"blank"`
	// Board is what the chosen tracker adds, and NoBoard why the plan is without it.
	Board   *plannedBoard `json:"board"`
	NoBoard string        `json:"noBoard"`
	// Described says that the default branch has a board already, so that none is offered.
	Described bool `json:"described"`
}

// plannedBoard is the file of the process before and after, and the board as it is read back from it. No other list of
// the plan names the file then.
type plannedBoard struct {
	Old     string              `json:"old"`
	New     string              `json:"new"`
	Created bool                `json:"created"`
	Board   settings.BoardShown `json:"board"`
}

// tracker is what a person chose for the cards of the folder, with the short id of the place they stand in.
type tracker struct {
	settings.SectionForm
	Kind  string `json:"kind"`
	Short string `json:"short"`
}

// added is a file a bare plan adds, whole; changed is one it changes, as it is and as it becomes.
type added struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type changed struct {
	Path string `json:"path"`
	Was  string `json:"was"`
	Now  string `json:"now"`
}

type profile struct {
	Name    string `json:"name"`
	Because string `json:"because"`
}

type branch struct {
	On     string    `json:"on"`
	Commit string    `json:"commit"`
	Files  int       `json:"files"`
	Since  time.Time `json:"since"`
	// Bare says that the folder had no Jig before the branch.
	Bare bool `json:"bare"`
	// Board says that the default branch describes a board.
	Board bool `json:"board"`
}

// words are what the folder's forge calls itself and its pull request.
type words struct {
	Service string `json:"service"`
	Request string `json:"request"`
	Tool    string `json:"tool"`
}

// document is a proposed text word for word, named by the digest a decision on it goes by.
type document struct {
	Path   string `json:"path"`
	Text   string `json:"text"`
	Digest string `json:"digest"`
}

// reading is what an agent proposed for a folder.
type reading struct {
	// Commit is the one it read, Read what it says it read of the Files of it.
	Commit    string     `json:"commit"`
	Files     int        `json:"files"`
	Read      int        `json:"read"`
	NotRead   []string   `json:"notRead"`
	Unsure    []string   `json:"unsure"`
	Documents []document `json:"documents"`
	USD       float64    `json:"usd"`
	Priced    bool       `json:"priced"`
	Seconds   int        `json:"seconds"`
	At        time.Time  `json:"at"`
}

type answer struct {
	// Forge is null where no forge is asked: the page then has its usual words.
	Forge *words `json:"forge"`
	State string `json:"state"`
	// Error says why the folder cannot be taken up, or why a press did nothing.
	Error string `json:"error"`
	// Moved says that the plan a yes was given to is no longer the one there is.
	Moved   bool   `json:"moved"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Project string `json:"project"`
	// Trust is the person's answer about the folder; while State is "trust" nothing else is shown.
	Trust nodes.Trust `json:"trust"`
	// Address is the repository's origin as text.
	Address *string `json:"address"`
	// Add says that the folder can be added as it is, Noted that it is on the list of those being
	// connected, NoRepository that one can be made in it.
	Add          bool     `json:"add"`
	Noted        bool     `json:"noted"`
	NoRepository bool     `json:"noRepository"`
	Plan         *plan    `json:"plan"`
	Branch       *branch  `json:"branch"`
	Unpushed     []commit `json:"unpushed"`
	// Reading is null where nothing is proposed.
	Reading *reading `json:"reading"`
	// Barred says why no pull request can be opened of a waiting branch.
	Barred string `json:"barred"`
	// Place is what Reel made in a tracker for the folder, or asked for; null for none.
	Place *settings.PlaceShown `json:"place"`
	// Limits are what will not work with what the folder holds, as its git says.
	Limits []limit `json:"limits"`
}

// limit is one thing that will not work, why, and the way around it, "" for none. Unknown is one that nobody could tell.
type limit struct {
	What    string `json:"what"`
	Why     string `json:"why"`
	Way     string `json:"way"`
	Unknown bool   `json:"unknown"`
}

func limits(all []attach.Limit) []limit {
	out := []limit{}
	for _, l := range all {
		out = append(out, limit{l.What, visible([]byte(l.Why)), l.Way, l.Unknown})
	}
	return out
}

// held are the limits that the folder's own git tells of, and why they are not all known.
func held(all []attach.Limit, unread error) []limit {
	out := limits(all)
	if unread != nil {
		out = append(out, limit{What: "What else this folder holds", Why: plain(unread), Unknown: true})
	}
	return out
}

// Show is the page. What the folder holds comes after it: reading it starts git.
func (h *Handler) Show(r *web.Request) *web.Response {
	return inertia.Render("Connect", inertia.Props{"path": r.URL.Query().Get("path"), "startable": h.NoAgents,
		"tracker": h.Boards != nil && h.Boards.KeepsTrackers() == nil})
}

// Look answers with what connecting the folder would do.
func (h *Handler) Look(r *web.Request) *web.Response {
	return web.JSON(h.look(r, r.URL.Query().Get("path"), nil))
}

// LookWith is Look with a tracker, which the page alone holds until the commit.
func (h *Handler) LookWith(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(h.look(r, in.Path, in.Tracker))
}

// chosen is the tracker as the plan takes it, nil for none.
func (h *Handler) chosen(ctx context.Context, path, account string, t *tracker) (*attach.Tracker, error) {
	if t == nil {
		return nil, nil
	}
	if h.Boards == nil {
		return nil, errors.New("this Reel moves no cards")
	}
	folder, err := h.Acts.Unlisted(ctx, h.Home, path)
	if err != nil {
		return nil, err
	}
	out, err := h.Boards.ChosenTracker(ctx, lead.BoardAt{Folder: folder, Account: account, Kind: t.Kind}, t.Draft(), t.Short)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (h *Handler) look(ctx context.Context, path string, t *tracker) answer {
	ctx, cancel := context.WithTimeout(ctx, lookWithin)
	defer cancel()
	out := answer{State: stateRefused, Path: path, Unpushed: []commit{}, Limits: []limit{}}
	out.Project, out.Add = h.Acts.Listed(ctx, h.Home, path)
	// Until a yes nothing of the folder is taken up: the page asks first.
	if asked, err := h.Acts.Asked(ctx, h.Home, path); err == nil {
		out.Trust = asked.Trust
		if address, err := foldergit.Origin(ctx, "git", asked.Path); err == nil {
			out.Address = &address
		}
		if asked.Trust.Allows() != nil {
			out.State, out.Path, out.Name = stateTrust, asked.Path, filepath.Base(asked.Path)
			// A branch of a connection that waits can be taken back without the yes.
			if b, ok := h.Acts.WaitingBranch(ctx, h.Home, asked.Path); ok {
				out.Branch = shownBranch(b)
			}
			return out
		}
	}
	with, noBoard := h.chosen(ctx, path, "", t)
	seen, err := h.Acts.Look(ctx, h.Home, path, with)
	if err != nil {
		h.Log.Info("a folder cannot be looked at", "error", plain(err))
		out.Error, out.NoRepository = plain(err), h.Acts.NoRepository(h.Home, path)
		out.Name = filepath.Base(path)
		return out
	}
	out.Path, out.Name, out.Project, out.Noted = seen.Path, filepath.Base(seen.Path), seen.Project, seen.Noted
	out.Place = settings.ShowPlace(seen.Place)
	if h.Words != nil && seen.Why == nil {
		w := frame.Words(ctx, h.Words, seen.Path)
		tool, _, _ := strings.Cut(w.SignIn, " ")
		out.Forge = &words{w.Service, w.Request, tool}
	}
	// Nothing to add in a repository that has no commit.
	if errors.Is(seen.Why, attach.ErrNoCommit) {
		out.Add = false
	}
	// A folder without a plan may still be added as it is.
	if seen.Why == nil || out.Add {
		out.Limits = held(seen.Facts.Limits(), seen.Unread)
	}
	switch {
	case seen.Why != nil:
		out.Error = plain(seen.Why)
	case seen.Plan != nil:
		out.State, out.Plan = statePlan, planned(*seen.Plan)
		out.Plan.Described = seen.Branch.Board
		if noBoard = cmp.Or(noBoard, seen.Plan.NoBoard); noBoard == nil && seen.Plan.Board != nil {
			out.Plan.Board, noBoard = h.shownBoard(*seen.Plan.Board)
		}
		if noBoard != nil {
			out.Plan.NoBoard = plain(noBoard)
		}
		if seen.Reading != nil {
			out.Reading = proposed(*seen.Reading)
		}
	default:
		b := seen.Branch
		out.State = string(b.State)
		out.Branch = shownBranch(b)
		out.Unpushed = commits(seen.Unpushed)
		if seen.Barred != nil {
			out.Barred = plain(seen.Barred)
		}
	}
	return out
}

func shownBranch(b attach.Branch) *branch {
	return &branch{b.On, b.Commit, b.Files, b.Since, b.Bare, b.Board}
}

func (h *Handler) shownBoard(b attach.AddedBoard) (*plannedBoard, error) {
	out := &plannedBoard{Old: visible(b.Old), New: visible(b.New), Created: !b.Had, Board: settings.BoardShown{Found: true}}
	return out, out.Board.Show(b.Setup, h.Boards)
}

func commits(all []attach.Commit) []commit {
	out := []commit{}
	for _, c := range all {
		out = append(out, commit{c.Hash, c.Title})
	}
	return out
}

// proposed is the reading as the page shows it, the documents in the order of the forms.
func proposed(r attach.Reading) *reading {
	out := &reading{Commit: r.Commit, Files: r.Files, Read: r.Read, USD: r.USD, Priced: r.Priced, Seconds: int(r.Took.Seconds()), At: r.At,
		NotRead: []string{}, Unsure: []string{}, Documents: []document{}}
	for _, note := range r.NotRead {
		out.NotRead = append(out.NotRead, visible([]byte(note)))
	}
	for _, note := range r.Unsure {
		out.Unsure = append(out.Unsure, visible([]byte(note)))
	}
	for _, path := range []string{attach.Glossary, attach.Architecture, attach.Rules} {
		if text, there := r.Documents[path]; there {
			out.Documents = append(out.Documents, document{path, visible([]byte(text)), attach.TextDigest(text)})
		}
	}
	return out
}

// hooks are the files Jig shares with a tool: a plan writes them anew without its hooks.
var hooks = []string{".claude/settings.json", ".codex/hooks.json"}

func planned(p attach.Proposal) *plan {
	out := &plan{Jig: p.Jig, Base: p.Base, On: p.On, Branch: p.Branch, Digest: p.Digest(), Uncommitted: p.Uncommitted, OwnHooks: p.OwnHooks,
		Questions: []question{}, Goes: []gone{}, Cleared: []string{}, Comes: []string{}, Unpushed: commits(p.Unpushed),
		Notes: append([]string{}, p.Notes...), Mentions: append([]string{}, p.Mentions...), OpenTasks: append([]string{}, p.OpenTasks...)}
	for _, q := range p.Questions {
		asked := question{ID: q.ID, Path: q.Path, What: q.What, Unknown: q.Was == nil, Was: visible(q.Was), Now: visible(q.Now)}
		out.Questions = append(out.Questions, asked)
	}
	out.Bare, out.Added, out.Changed, out.Profiles = p.Bare, []added{}, []changed{}, []profile{}
	out.Kept, out.Blank = append([]string{}, p.Kept...), append([]string{}, p.Blank...)
	for _, f := range p.Profiles {
		out.Profiles = append(out.Profiles, profile{f.Name, f.Because})
	}
	var removed []string
	for _, c := range p.Preview() {
		if p.Board != nil && c.Path == process.ProjectPath {
			continue
		}
		if p.Bare {
			if was, held := p.Was[c.Path]; held {
				out.Changed = append(out.Changed, changed{c.Path, visible(was), visible(c.Content)})
			} else {
				out.Added = append(out.Added, added{c.Path, visible(c.Content)})
			}
			continue
		}
		switch {
		case c.Mode == "":
			removed = append(removed, c.Path)
		case slices.Contains(hooks, c.Path):
			out.Cleared = append(out.Cleared, c.Path)
		default:
			out.Comes = append(out.Comes, c.Path)
		}
	}
	out.Goes = grouped(removed)
	return out
}

// visible is a file as a person can read it whole: what is no text, or would hide or turn around what
// stands beside it, is written out. A yes to an edited file is a yes to what was shown of it.
func visible(content []byte) string {
	var b strings.Builder
	for len(content) > 0 {
		r, size := utf8.DecodeRune(content)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, content[0])
		case r == '\n' || r == '\t' || unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		}
		content = content[size:]
	}
	return b.String()
}

// grouped puts the files of one of a project's folders, such as .ai/scripts/, on one line.
func grouped(paths []string) []gone {
	folder := func(path string) string {
		parts := strings.SplitN(path, "/", 3)
		if len(parts) < 3 {
			return path
		}
		return parts[0] + "/" + parts[1] + "/"
	}
	count, first := map[string]int{}, map[string]string{}
	var order []string
	for _, path := range paths {
		of := folder(path)
		if count[of]++; count[of] == 1 {
			first[of], order = path, append(order, of)
		}
	}
	out := []gone{}
	for _, of := range order {
		if count[of] == 1 {
			out = append(out, gone{Path: first[of]})
		} else {
			out = append(out, gone{of, count[of]})
		}
	}
	return out
}

type form struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Digest  string `json:"digest"`
	Account string `json:"account"`
	// Commit is the one the page showed on the branch.
	Commit string `json:"commit"`
	// Sent and Pull are what was shown of the forge to the one who takes the connection back.
	Sent bool   `json:"sent"`
	Pull string `json:"pull"`
	// Yes are the IDs of the questions that were answered.
	Yes []string `json:"yes"`
	// Decisions are on the proposed documents.
	Decisions []decision `json:"decisions"`
	// Tracker is the one the plan was shown with, or is to be; null for none.
	Tracker *tracker `json:"tracker"`
}

type decision struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	Accept bool   `json:"accept"`
}

// answered is what a person says of a project, or else of the folder at path.
type answered struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Yes     bool   `json:"yes"`
}

// Trust takes the person's answer whether they trust the project.
func (h *Handler) Trust(r *web.Request) *web.Response {
	in, err := r.Bind[answered]()
	if err != nil {
		return web.Fail(err)
	}
	if err := h.Acts.SetTrust(r, h.Home, in.Project, in.Path, in.Yes); err != nil {
		h.Log.Warn("an answer about trust was not taken", "error", plain(err))
		return web.JSON(sent{Error: plain(err)})
	}
	return web.JSON(sent{})
}

// Connect makes the commit of the plan that was shown.
func (h *Handler) Connect(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	yes := map[string]bool{}
	for _, id := range in.Yes {
		yes[id] = true
	}
	with, err := h.chosen(r, in.Path, in.Account, in.Tracker)
	if err != nil {
		return web.JSON(answer{Error: plain(err)})
	}
	shown := acts.Shown{Base: in.Base, Digest: in.Digest, Yes: yes, Tracker: with}
	for _, d := range in.Decisions {
		shown.Decisions = append(shown.Decisions, acts.Decision{Path: d.Path, Digest: d.Digest, Accept: d.Accept})
	}
	_, err = h.Acts.Connect(r, h.Home, in.Path, shown)
	switch {
	case errors.Is(err, attach.ErrMoved):
		out := h.look(r, in.Path, in.Tracker)
		out.Moved = true
		return web.JSON(out)
	case err != nil:
		h.Log.Info("a folder was not connected", "error", plain(err))
		return web.JSON(answer{Error: plain(err)})
	}
	return web.JSON(h.look(r, in.Path, nil))
}

type sent struct {
	Error  string `json:"error"`
	URL    string `json:"url"`
	Number int    `json:"number"`
	// Accounts are the logins to choose from, of the service they are of.
	Accounts []string `json:"accounts"`
	Service  string   `json:"service"`
}

// Send sends the branch of the folder and opens its pull request.
func (h *Handler) Send(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	ctx, cancel := context.WithTimeout(r, sendWithin)
	defer cancel()
	pr, err := h.Acts.SendConnection(ctx, h.Home, in.Path, in.Account, in.Commit)
	var choose *runs.ChooseAccount
	switch {
	case errors.As(err, &choose) && len(choose.Logins) > 0:
		return web.JSON(sent{Accounts: choose.Logins, Service: choose.Service})
	case err != nil:
		h.Log.Info("a connection's branch was not sent", "error", plain(err))
		return web.JSON(sent{Error: plain(err)})
	}
	return web.JSON(sent{URL: pr.URL, Number: pr.Number})
}

// TakeBack gives up the connection of the folder.
func (h *Handler) TakeBack(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	ctx, cancel := context.WithTimeout(r, sendWithin)
	defer cancel()
	err = h.Acts.TakeBack(ctx, h.Home, in.Path, in.Account, forge.Taken{Commit: in.Commit, Sent: in.Sent, Pull: in.Pull})
	var choose *runs.ChooseAccount
	switch {
	case errors.As(err, &choose) && len(choose.Logins) > 0:
		return web.JSON(sent{Accounts: choose.Logins, Service: choose.Service})
	case err != nil:
		h.Log.Info("a connection was not taken back", "error", plain(err))
		return web.JSON(sent{Error: plain(err)})
	}
	return web.JSON(sent{})
}

type request struct {
	Error string `json:"error"`
	// Remote is what the forge holds of the branch, Pull what it has of its pull request.
	Remote string `json:"remote"`
	Pull   string `json:"pull"`
	URL    string `json:"url"`
	// NoOrigin says that there is no forge to hold anything.
	NoOrigin bool `json:"noOrigin"`
	// Accounts are the logins to choose from, of the service they are of.
	Accounts []string `json:"accounts"`
	Service  string   `json:"service"`
}

// Request answers with what the forge holds of the folder's branch.
func (h *Handler) Request(r *web.Request) *web.Response {
	ctx, cancel := context.WithTimeout(r, lookWithin)
	defer cancel()
	query := r.URL.Query()
	got, err := h.Acts.ConnectionRequest(ctx, h.Home, query.Get("path"), query.Get("account"))
	out := request{Remote: string(got.Remote), Pull: string(got.Pull), URL: got.PullRequest.URL, NoOrigin: got.NoOrigin}
	var choose *runs.ChooseAccount
	switch {
	case errors.As(err, &choose) && len(choose.Logins) > 0:
		out.Accounts, out.Service = choose.Logins, choose.Service
	case err != nil:
		out.Error = plain(err)
	}
	return web.JSON(out)
}

type limited struct {
	Limits []limit `json:"limits"`
}

// Limits answers with what the forge of the folder's origin does not allow. It is asked once the folder is shown. Where
// no look told of the folder itself, as after a yes in the settings, folder=yes asks for that too, and about no connection.
func (h *Handler) Limits(r *web.Request) *web.Response {
	ctx, cancel := context.WithTimeout(r, lookWithin)
	defer cancel()
	query := r.URL.Query()
	path, settled, out := query.Get("path"), query.Get("folder") == "yes", limited{[]limit{}}
	if settled {
		out.Limits = held(h.Acts.FolderLimits(ctx, h.Home, path))
	}
	got, err := h.Acts.ConnectionLimits(ctx, h.Home, path, query.Get("account"), !settled)
	out.Limits = append(out.Limits, limits(got)...)
	if err != nil {
		out.Limits = append(out.Limits, limit{What: "Sending the work", Why: plain(err), Unknown: true})
	}
	return web.JSON(out)
}

// Forget takes the folder off the list of those being connected.
func (h *Handler) Forget(r *web.Request) *web.Response {
	in, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	if err := h.Acts.ForgetConnection(r, in.Path); err != nil {
		h.Log.Warn("a folder cannot be forgotten", "error", err)
		return web.JSON(sent{Error: plain(err)})
	}
	return web.JSON(sent{})
}

type row struct {
	Path  string    `json:"path"`
	Name  string    `json:"name"`
	State string    `json:"state"`
	Why   string    `json:"why"`
	Since time.Time `json:"since"`
	// Reading says that an agent's documents wait for the person.
	Reading bool `json:"reading"`
	// Trust is the person's answer about the folder.
	Trust nodes.Trust `json:"trust"`
}

type rows struct {
	Error string `json:"error"`
	Rows  []row  `json:"rows"`
}

// Rows are the folders being connected, each as it stands.
func (h *Handler) Rows(r *web.Request) *web.Response {
	all, err := h.Acts.Connecting(r)
	if err != nil {
		h.Log.Warn("the folders being connected cannot be read", "error", err)
		return web.JSON(rows{Error: plain(err), Rows: []row{}})
	}
	out := rows{Rows: []row{}}
	for _, c := range all {
		one := row{Path: c.Path, Name: filepath.Base(c.Path), State: string(c.Branch.State), Since: c.Branch.Since, Reading: c.Proposed, Trust: c.Trust}
		if c.Why != nil {
			one.State, one.Why = stateRefused, plain(c.Why)
		}
		out.Rows = append(out.Rows, one)
	}
	return web.JSON(out)
}

// password is the part of an address before its host, which may hold one.
var password = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s'"]*@`)

// plain is an error as a person reads it, with no known kind of key and no password in it.
func plain(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "It took too long and was stopped. Try again."
	case errors.Is(err, context.Canceled):
		return "It was stopped before it ended. Try again."
	}
	words := password.ReplaceAllString(strings.ReplaceAll(err.Error(), "ship: ", ""), "$1")
	return frame.Said(errors.New(string(artifacts.Redact([]byte(words)))))
}
