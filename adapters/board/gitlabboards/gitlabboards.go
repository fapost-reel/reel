// Package gitlabboards sets up a team's board in GitLab with the token that glab holds: it lists the boards of the
// project, reads their lists and writes the section that adapters/board/httpapi moves the cards by. It asks the server
// of the repository and never which labels an issue has: where a card stands is what the board itself says. What it
// knows of GitLab is what the public documentation and source said on 2026-12-31; no live one was asked.
package gitlabboards

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/tracker"
)

const (
	// Kind is what the records know a board of GitLab by, and what adapters/forge/gitlab marks its repositories with.
	// Program is what a section calls the holder of its token.
	Kind    = "gitlab"
	Program = "glab"

	public  = "gitlab.com"
	scheme  = "https://"
	graphql = "/api/graphql"
	boards  = "/-/boards/"
	boardID = "gid://gitlab/Board/"
	first   = "Open"
	last    = "Closed"
)

// Connector is the port external.Connector. HTTP is the client that moves the cards too, so both keep one distance.
type Connector struct {
	HTTP *httpapi.Board
}

var _ external.Connector = (*Connector)(nil)

var (
	bearer = external.BoardAuth{From: Program, Header: "Authorization", Prefix: "Bearer "}
	number = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
	// project is the path of one: its groups, then its own name.
	project = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9._-]{0,254}/)+[A-Za-z0-9_][A-Za-z0-9._-]{0,254}$`)
	// A new board holds Open and Closed alone, and a person adds the lists there anyway.
	errNoneMade = errors.New("Reel makes no board in GitLab: make it there, then read the list again")
)

func (*Connector) Words(r forge.Repository) external.TrackerWords {
	host, site := public, ""
	if r.Kind == Kind {
		host = r.Host
		site = scheme + host + "/" + r.Owner + "/" + r.Name + "/-/boards"
	}
	return external.TrackerWords{
		Kind: Kind, Title: "GitLab boards", Name: "GitLab", Host: host, Address: scheme + host, Program: Program,
		Noun: "board", None: "The project has no board yet.", Site: site,
		// The page counts them, so none is an empty list.
		Templates: []external.PlaceTemplate{},
		Fieldless: "the board has no lists",
		Columns:   "The lists of the board, in its order.",
		Effect:    "A card led to Closed closes its issue, and one led out of it opens the issue again.",
	}
}

func (*Connector) Numbers(string) external.Numbers {
	return external.Numbers{Example: "1", Pattern: "[0-9]+"}
}

// Whose asks the server at the address for the login of a token: glab holds one for a server, whoever signed in last.
func Whose(ctx context.Context, b *httpapi.Board, address string, token []byte) (string, error) {
	var me struct{ Username string }
	_, err := b.Read(ctx, address, bearer, external.Request{Method: http.MethodGet, URL: address + "/api/v4/user"}, token, &me)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) && e.Status == http.StatusForbidden {
		e.Right, e.Why = true, "GitLab does not let the token glab holds for "+strings.TrimPrefix(address, scheme)+" say whose it is (HTTP 403), so it most likely lacks the scope api. "+signIn(address)
	}
	if err != nil {
		return "", err
	}
	login := external.Shown(me.Username)
	if strings.TrimSpace(login) == "" {
		return "", httpapi.Unusable("GitLab does not say whose the token is")
	}
	return login, nil
}

// unsaid are the answers of a GitLab that does not say what the token may: an older one has no such address, and one of
// another kind, or of rights chosen one by one, may not ask. The first refusal says it then.
var unsaid = []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound}

func (c *Connector) Who(ctx context.Context, at external.TrackerAt) (external.Asker, error) {
	login, err := Whose(ctx, c.HTTP, at.Address, at.Token)
	if err != nil {
		return external.Asker{}, err
	}
	var rights struct{ Scopes []string }
	_, err = c.HTTP.Read(ctx, at.Address, bearer, external.Request{Method: http.MethodGet, URL: at.Address + "/api/v4/personal_access_tokens/self"}, at.Token, &rights)
	if e := (*external.TrackerError)(nil); err != nil && !(errors.As(err, &e) && slices.Contains(unsaid, e.Status)) {
		return external.Asker{}, err
	}
	if len(rights.Scopes) > 0 && !slices.Contains(rights.Scopes, "api") && !slices.Contains(rights.Scopes, "granular") {
		return external.Asker{}, &external.TrackerError{Status: http.StatusForbidden, Left: true, Right: true,
			Why: "The token glab holds for " + login + " on " + strings.TrimPrefix(at.Address, scheme) + " lacks the scope api. " + signIn(at.Address)}
	}
	return external.Asker{ID: login, Login: login}, nil
}

func signIn(address string) string {
	return "Run `glab auth login --hostname " + strings.TrimPrefix(address, scheme) + "` with a personal token of the scopes api and write_repository, then look again"
}

const placesQuery = `query($path:ID!){project(fullPath:$path){boards(first:100){nodes{id name}}}}`

// Places are the first hundred boards of the project by their names. GitLab searches none, so the search is among those.
func (c *Connector) Places(ctx context.Context, at external.TrackerAt, search string) (places []external.TrackerPlace, more bool, err error) {
	var answer struct {
		Project *struct {
			Boards struct{ Nodes []struct{ ID, Name string } }
		}
	}
	path := at.Owner + "/" + at.Repository
	if err := c.query(ctx, at, placesQuery, map[string]any{"path": path}, &answer); err != nil {
		return nil, false, err
	}
	if answer.Project == nil {
		return nil, false, httpapi.Unusable("GitLab does not show the project to this account")
	}
	for _, b := range answer.Project.Boards.Nodes {
		id := strings.TrimPrefix(b.ID, boardID)
		if number.MatchString(id) && strings.Contains(strings.ToLower(b.Name), strings.ToLower(search)) {
			places = append(places, external.TrackerPlace{ID: id, Name: external.Shown(b.Name), Page: at.Address + "/" + path + boards + id})
		}
	}
	return places, false, nil
}

const listsQuery = `query($path:ID!,$board:BoardID!){project(fullPath:$path){board(id:$board){lists(first:100){nodes{id title listType}}}}}`

// Fields is one field, the lists of the board. Every board ends with Closed, so that one is not said to be Resolved: a
// card that is led nowhere else at the end is led there.
func (c *Connector) Fields(ctx context.Context, at external.TrackerAt, place string) ([]external.StateField, error) {
	if !number.MatchString(place) {
		return nil, httpapi.Unsent("choose a board of the list")
	}
	var answer struct {
		Project *struct {
			Board *struct {
				Lists struct {
					Nodes []struct{ ID, Title, ListType string }
				}
			}
		}
	}
	if err := c.query(ctx, at, listsQuery, map[string]any{"path": at.Owner + "/" + at.Repository, "board": boardID + place}, &answer); err != nil {
		return nil, err
	}
	if answer.Project == nil || answer.Project.Board == nil {
		return nil, httpapi.Unusable("GitLab does not show the board to this account")
	}
	field := external.StateField{ID: "lists", Name: "lists"}
	for _, l := range answer.Project.Board.Lists.Nodes {
		name, fit := l.Title, true
		switch l.ListType {
		case "backlog":
			name = first
		case "closed":
			name = last
		case "label":
			// A label may be called as one of the two is.
			fit = name != first && name != last
		default:
			return nil, httpapi.Unusable("This board has lists by person, milestone, iteration or status. A card may stand in two of those at once, so Reel cannot say where it is. Choose a board whose lists are labels")
		}
		id := l.ID[strings.LastIndex(l.ID, "/")+1:]
		twice := slices.ContainsFunc(field.Columns, func(c external.StateColumn) bool { return c.Name == name })
		if !fit || twice || !number.MatchString(id) || name == "" || external.Shown(name) != name || strings.TrimSpace(name) != name {
			field.Unfit = append(field.Unfit, external.Shown(name))
			continue
		}
		field.Columns = append(field.Columns, external.StateColumn{ID: id, Name: name})
	}
	return []external.StateField{field}, nil
}

func (*Connector) Check(external.PlaceDraft) error { return errNoneMade }

func (*Connector) Create(context.Context, external.TrackerAt, external.PlaceDraft) (external.TrackerPlace, error) {
	return external.TrackerPlace{}, httpapi.Unsent(errNoneMade.Error())
}

func (*Connector) Find(context.Context, external.TrackerAt, external.PlaceDraft) (external.TrackerPlace, bool, error) {
	return external.TrackerPlace{}, false, httpapi.Unsent(errNoneMade.Error())
}

func (c *Connector) Try(ctx context.Context, at external.TrackerAt, what external.Setup, issue string) (string, error) {
	if !number.MatchString(issue) {
		return "", httpapi.Unsent("this is no number of an issue")
	}
	request, err := what.ReadRequest(issue)
	if err != nil {
		return "", httpapi.Unsent("the request cannot be made")
	}
	var answer any
	if _, err := c.HTTP.Read(ctx, at.Address, bearer, request, at.Token, &answer); err != nil {
		return "", err
	}
	card, err := what.Card(answer)
	if err != nil {
		return "", httpapi.Unusable("GitLab does not say where the card is: " + err.Error())
	}
	return external.Shown(card.Column), nil
}

// forms are the sections that a release of Reel has written, the newest last. One that was released never changes: a
// team's section stays as it was written, and the token of glab goes with no other.
var forms = []func(external.SectionDraft) external.DeclaredBoard{
	func(draft external.SectionDraft) external.DeclaredBoard {
		path := draft.Owner + "/" + draft.Repository
		of := func(more map[string]any) map[string]any {
			more["path"], more["board"], more["issue"] = path, boardID+draft.Place, "{issue}"
			return more
		}
		lists := "data.project.board.lists.nodes[issuesCount=1]"
		return external.DeclaredBoard{
			HTTP: &external.BoardHTTP{Address: draft.Address, Page: draft.Address + "/" + path + boards + draft.Place, Auth: bearer,
				Who: external.Whose{Call: external.Call{Get: "/api/v4/user"}, Name: "username"}},
			Columns: draft.Columns, IDs: draft.IDs, Policy: draft.Policy, Moves: draft.Moves,
			Read: external.Reading{
				Call: external.Call{Post: graphql, Body: map[string]any{
					"query":     `query($path:ID!,$board:BoardID!,$issue:String!){project(fullPath:$path){board(id:$board){lists(first:100,issueFilters:{iids:[$issue]}){nodes{id title issuesCount}}}}}`,
					"variables": of(map[string]any{})}},
				Column: lists + ".title", ColumnID: lists + ".id"},
			Move: external.Call{Post: graphql, Body: map[string]any{
				"query":     `mutation($path:ID!,$board:BoardID!,$issue:String!,$from:ID!,$to:ID!){issueMoveList(input:{projectPath:$path,boardId:$board,iid:$issue,fromListId:$from,toListId:$to}){errors}}`,
				"variables": of(map[string]any{"from": "{from_id}", "to": "{column_id}"})}},
		}
	},
}

// fit says what of a choice is no name GitLab gives, so that it could stand for more in a section.
func fit(draft external.SectionDraft) error {
	switch {
	case tracker.CheckAddress(draft.Address) != nil:
		return errors.New("the address is not that of a GitLab")
	case !project.MatchString(draft.Owner + "/" + draft.Repository):
		return errors.New("the project has a name that Reel cannot write in the section")
	case !number.MatchString(draft.Place):
		return errors.New("choose a board of the list")
	case len(draft.Columns) == 0:
		return errors.New("choose the columns")
	}
	return nil
}

func (*Connector) Sample(owner, repository string) external.SectionDraft {
	return external.SectionDraft{Owner: owner, Repository: repository, Place: "1", Field: "lists",
		Columns: []string{first, last}, IDs: map[string]string{first: "1", last: "2"}, Policy: external.Forward, Moves: external.BoardMoves{Merged: last}}
}

// Section leaves the page that was chosen: it is made of the same parts as the requests, so that both are of one board.
func (*Connector) Section(draft external.SectionDraft) (external.DeclaredBoard, error) {
	if err := fit(draft); err != nil {
		return external.DeclaredBoard{}, err
	}
	ids := map[string]string{}
	for _, column := range draft.Columns {
		ids[column] = draft.IDs[column]
	}
	draft.IDs = ids
	return forms[len(forms)-1](draft), nil
}

// Takes says why the token of glab may not go with a section: it may write to every project of the person, so it goes
// with the requests that a release of Reel wrote and with no other. The columns, and what leads to them, are the team's.
func Takes(what external.Setup) error {
	variables, _ := what.Move.Body["variables"].(map[string]any)
	path, _ := variables["path"].(string)
	board, _ := variables["board"].(string)
	at := strings.LastIndex(path, "/")
	draft := external.SectionDraft{Address: what.HTTP.Address, Owner: path[:max(at, 0)], Repository: path[at+1:], Place: strings.TrimPrefix(board, boardID), Columns: what.Columns, IDs: what.IDs}
	if fit(draft) == nil {
		asks := func(d external.DeclaredBoard) []byte {
			// Of a board that was checked, so that it can be written.
			content, _ := json.Marshal([]any{d.HTTP, d.Read, d.Move})
			return content
		}
		for _, form := range forms {
			if bytes.Equal(asks(form(draft)), asks(what.DeclaredBoard)) {
				return nil
			}
		}
	}
	return errors.New("the token of glab goes only with the requests that Reel's own setup writes, and this section has others: " +
		"set the board up again on the page, or update Reel if a newer one wrote it. With http.auth.from taken out it may ask what it likes, by a token you type")
}

// query asks by GraphQL and reads the data of the answer into into, which keeps what it holds where there is none.
func (c *Connector) query(ctx context.Context, at external.TrackerAt, text string, variables map[string]any, into any) error {
	body, err := json.Marshal(map[string]any{"query": text, "variables": variables})
	if err != nil {
		return httpapi.Unsent("the request cannot be made")
	}
	answer := struct{ Data any }{into}
	_, err = c.HTTP.Read(ctx, at.Address, bearer, external.Request{Method: http.MethodPost, URL: at.Address + graphql, Body: body}, at.Token, &answer)
	return err
}
