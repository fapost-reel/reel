// Package githubprojects sets up a team's board in GitHub Projects with the token that gh holds: it lists the projects
// of the repository and of its owner, reads their columns, makes a project and writes the section that
// adapters/board/httpapi moves the cards by. What it knows of GitHub is what the public documentation and schema said
// on 2026-12-30; no live one was asked.
package githubprojects

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	// Kind is what the records know a board of GitHub by, and Program what a section calls the holder of its token.
	Kind    = "github"
	Program = "gh"

	address = "https://api.github.com"
	site    = "https://github.com/"
)

// Connector is the port external.Connector. HTTP is the client that moves the cards too, so both keep one distance.
// It asks api.github.com alone, whatever address it is given.
type Connector struct {
	HTTP *httpapi.Board
}

var _ external.Connector = (*Connector)(nil)

var (
	bearer = external.BoardAuth{From: Program, Header: "Authorization", Prefix: "Bearer "}
	// nodeID is an id of GitHub that a place in an answer can name.
	nodeID     = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,100}$`)
	repository = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}/[A-Za-z0-9._-]{0,99}[A-Za-z0-9_-]$`)
	page       = regexp.MustCompile(`^https://github\.com/(orgs|users)/[A-Za-z0-9_-]{1,100}/projects/[0-9]{1,10}$`)
	number     = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

func (*Connector) Words(r forge.Repository) external.TrackerWords {
	return external.TrackerWords{
		Kind: Kind, Title: "GitHub Projects", Name: "GitHub", Host: "github.com", Address: address, Program: Program,
		Noun: "project", None: "There is no open project that this account may change.",
		Where: fmt.Sprintf("of %s, linked to %s/%s", r.Owner, r.Owner, r.Name),
		// The page counts them, so none is an empty list.
		Templates: []external.PlaceTemplate{},
		Issues:    "turn on Auto-add in the project's workflows, or add them yourself",
		Fieldless: "the project has no field with a single choice",
		Columns:   "The values of {field} in the order your cards go through them. GitHub does not say which of these end an issue.",
	}
}

func (*Connector) Numbers(string) external.Numbers {
	return external.Numbers{Example: "1", Pattern: "[0-9]+"}
}

func (c *Connector) Who(ctx context.Context, at external.TrackerAt) (external.Asker, error) {
	var me struct{ Login string }
	header, err := c.ask(ctx, at, external.Request{Method: http.MethodGet, URL: address + "/user"}, &me)
	if err != nil {
		return external.Asker{}, err
	}
	login := external.Shown(me.Login)
	if strings.TrimSpace(login) == "" {
		return external.Asker{}, httpapi.Unusable("GitHub does not say whose the token is")
	}
	// Not every kind of token has its rights listed. Where they are not, the first refusal says it.
	if listed := header.Values("X-OAuth-Scopes"); len(listed) > 0 {
		scopes := strings.FieldsFunc(strings.Join(listed, ","), func(r rune) bool { return r == ',' || r == ' ' })
		if !slices.Contains(scopes, "project") {
			return external.Asker{}, &external.TrackerError{Why: noRight(login), Status: http.StatusForbidden, Left: true, Right: true}
		}
	}
	return external.Asker{ID: login, Login: login}, nil
}

func noRight(login string) string {
	return "gh holds no right to projects for " + login + ". Run `gh auth refresh --hostname github.com --scopes project`, then look again. " +
		"That command is for the account gh has active; for another one run `gh auth login --hostname github.com --scopes project`, which also makes it the active one on this Mac."
}

// project is one as GitHub gives it: with nothing in it where the list has a null.
type project struct {
	ID, Title, URL                    string
	Closed, Template, ViewerCanUpdate bool
	Creator                           *struct{ Login string }
}

type projects struct {
	Nodes    []project
	PageInfo struct{ HasNextPage bool }
}

func (p project) place() external.TrackerPlace {
	out := external.TrackerPlace{ID: p.ID, Name: external.Shown(p.Title)}
	if page.MatchString(p.URL) {
		out.Page = p.URL
	}
	if p.Creator != nil {
		out.By = external.Shown(p.Creator.Login)
	}
	return out
}

// A repository is asked for by the name origin has and not followed to a new one: its owner may be another than the page
// names.
const placesQuery = `query($owner:String!,$name:String!,$find:String){repository(owner:$owner,name:$name,followRenames:false){` +
	`projectsV2(first:50,query:$find,orderBy:{field:UPDATED_AT,direction:DESC}){nodes{...p} pageInfo{hasNextPage}} ` +
	`owner{... on ProjectV2Owner{projectsV2(first:50,query:$find,orderBy:{field:UPDATED_AT,direction:DESC}){nodes{...p} pageInfo{hasNextPage}}}}}} ` +
	`fragment p on ProjectV2{id title url closed template viewerCanUpdate}`

// Places are the projects of the repository, then the others of its owner.
func (c *Connector) Places(ctx context.Context, at external.TrackerAt, search string) (places []external.TrackerPlace, more bool, err error) {
	var answer struct {
		Repository *struct {
			ProjectsV2 projects
			Owner      struct{ ProjectsV2 projects }
		}
	}
	variables := map[string]any{"owner": at.Owner, "name": at.Repository, "find": nil}
	if search != "" {
		variables["find"] = search
	}
	if err := c.query(ctx, at, placesQuery, variables, &answer); err != nil {
		return nil, false, err
	}
	if answer.Repository == nil {
		return nil, false, httpapi.Unusable("GitHub does not show the projects of the repository")
	}
	own, all := answer.Repository.ProjectsV2, answer.Repository.Owner.ProjectsV2
	for _, p := range slices.Concat(own.Nodes, all.Nodes) {
		known := slices.ContainsFunc(places, func(o external.TrackerPlace) bool { return o.ID == p.ID })
		if p.ID != "" && !known && !p.Closed && !p.Template && p.ViewerCanUpdate {
			places = append(places, p.place())
		}
	}
	return places, own.PageInfo.HasNextPage || all.PageInfo.HasNextPage, nil
}

const fieldsQuery = `query($project:ID!){node(id:$project){... on ProjectV2{fields(first:100){nodes{... on ProjectV2SingleSelectField{id name isIssueField options{id name}}}}}}}`

// Fields are those with a single choice that the project has itself: one of the issues is set in another way.
func (c *Connector) Fields(ctx context.Context, at external.TrackerAt, place string) ([]external.StateField, error) {
	if !nodeID.MatchString(place) {
		return nil, httpapi.Unsent("choose a project of the list")
	}
	var answer struct {
		Node *struct {
			Fields struct {
				Nodes []struct {
					ID, Name     string
					IsIssueField bool
					Options      []struct{ ID, Name string }
				}
			}
		}
	}
	if err := c.query(ctx, at, fieldsQuery, map[string]any{"project": place}, &answer); err != nil {
		return nil, err
	}
	if answer.Node == nil {
		return nil, httpapi.Unusable("GitHub does not show the fields of the project")
	}
	var out []external.StateField
	for _, f := range answer.Node.Fields.Nodes {
		if f.ID == "" || f.IsIssueField {
			continue
		}
		field := external.StateField{ID: f.ID, Name: external.Shown(f.Name)}
		for _, o := range f.Options {
			twice := slices.ContainsFunc(field.Columns, func(c external.StateColumn) bool { return c.Name == o.Name })
			if twice || o.ID == "" || o.Name == "" || external.Shown(o.Name) != o.Name || strings.TrimSpace(o.Name) != o.Name {
				field.Unfit = append(field.Unfit, external.Shown(o.Name))
				continue
			}
			field.Columns = append(field.Columns, external.StateColumn{ID: o.ID, Name: o.Name})
		}
		out = append(out, field)
	}
	return out, nil
}

func (*Connector) Check(draft external.PlaceDraft) error {
	switch {
	case strings.TrimSpace(draft.Name) != draft.Name || draft.Name == "" || external.Shown(draft.Name) != draft.Name:
		return errors.New("a project has a name of up to 100 letters, with no blank around it and none that cannot be seen")
	case draft.Short+draft.Template != "":
		return errors.New("a project of GitHub has no short id and no template")
	}
	return nil
}

const (
	idsQuery    = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name,followRenames:false){id owner{id}}}`
	createQuery = `mutation($owner:ID!,$title:String!,$repository:ID!){createProjectV2(input:{ownerId:$owner,title:$title,repositoryId:$repository}){projectV2{id title url}}}`
)

func (c *Connector) Create(ctx context.Context, at external.TrackerAt, draft external.PlaceDraft) (external.TrackerPlace, error) {
	if err := c.Check(draft); err != nil {
		return external.TrackerPlace{}, httpapi.Unsent(err.Error())
	}
	var ids struct {
		Repository struct {
			ID    string
			Owner struct{ ID string }
		}
	}
	err := c.query(ctx, at, idsQuery, map[string]any{"owner": at.Owner, "name": at.Repository}, &ids)
	if err == nil && (ids.Repository.ID == "" || ids.Repository.Owner.ID == "") {
		err = httpapi.Unusable("GitHub does not show the repository")
	}
	if e := (*external.TrackerError)(nil); errors.As(err, &e) {
		// No project was asked for yet.
		e.Left = false
	}
	if err != nil {
		return external.TrackerPlace{}, err
	}
	var made struct {
		CreateProjectV2 struct{ ProjectV2 project }
	}
	err = c.query(ctx, at, createQuery, map[string]any{"owner": ids.Repository.Owner.ID, "title": draft.Name, "repository": ids.Repository.ID}, &made)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) && e.Status == http.StatusForbidden && !e.Right {
		e.Why = "GitHub does not let you create a project for " + at.Owner
	}
	if err == nil && made.CreateProjectV2.ProjectV2.ID == "" {
		err = httpapi.Unusable("GitHub does not say which project it made")
	}
	if err != nil {
		return external.TrackerPlace{}, err
	}
	return made.CreateProjectV2.ProjectV2.place(), nil
}

const findQuery = `query($owner:String!){repositoryOwner(login:$owner){... on ProjectV2Owner{projectsV2(first:100,orderBy:{field:CREATED_AT,direction:DESC}){nodes{id title url creator{login}}}}}}`

// Find looks among the hundred newest projects of the owner. Several may have one title.
func (c *Connector) Find(ctx context.Context, at external.TrackerAt, draft external.PlaceDraft) (external.TrackerPlace, bool, error) {
	var answer struct {
		RepositoryOwner *struct{ ProjectsV2 *projects }
	}
	if err := c.query(ctx, at, findQuery, map[string]any{"owner": at.Owner}, &answer); err != nil {
		return external.TrackerPlace{}, false, err
	}
	if answer.RepositoryOwner == nil || answer.RepositoryOwner.ProjectsV2 == nil {
		return external.TrackerPlace{}, false, httpapi.Unusable("GitHub does not show the projects of " + at.Owner)
	}
	var nameless *project
	for _, p := range answer.RepositoryOwner.ProjectsV2.Nodes {
		switch {
		case p.ID == "" || p.Title != draft.Name:
		case draft.Leader == "" || p.Creator != nil && p.Creator.Login == draft.Leader:
			return p.place(), true, nil
		case p.Creator == nil && nameless == nil:
			nameless = &p
		}
	}
	if nameless == nil {
		return external.TrackerPlace{}, false, nil
	}
	return nameless.place(), true, nil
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
	if _, err := c.ask(ctx, at, request, &answer); err != nil {
		return "", err
	}
	card, err := what.Card(answer)
	if err != nil {
		return "", httpapi.Unusable("GitHub shows no card of the issue: " + err.Error())
	}
	return external.Shown(card.Column), nil
}

// forms are the sections that a release of Reel has written, the newest last. One that was released never changes: a
// team's section stays as it was written, and the token of gh goes with no other.
var forms = []func(external.SectionDraft) external.DeclaredBoard{
	func(draft external.SectionDraft) external.DeclaredBoard {
		item := "data.resource.projectItems.nodes[project.id=" + draft.Place + "]"
		return external.DeclaredBoard{
			HTTP:    &external.BoardHTTP{Address: address, Page: draft.Page, Auth: bearer, Who: external.Whose{Call: external.Call{Get: "/user"}, Name: "login"}},
			Columns: draft.Columns, IDs: draft.IDs, Policy: draft.Policy, Moves: draft.Moves,
			Read: external.Reading{
				Call: external.Call{Post: "/graphql", Body: map[string]any{
					"query":     `query($url:URI!){resource(url:$url){... on Issue{projectItems(first:100,includeArchived:false){nodes{id project{id} fieldValues(first:100){nodes{... on ProjectV2ItemFieldSingleSelectValue{name field{... on ProjectV2SingleSelectField{id}}}}}}}}}}`,
					"variables": map[string]any{"url": site + draft.Owner + "/" + draft.Repository + "/issues/{issue}"}}},
				Item: item + ".id", Column: item + ".fieldValues.nodes[field.id=" + draft.Field + "].name", None: draft.Columns[0]},
			Move: external.Call{Post: "/graphql", Body: map[string]any{
				"query":     `mutation($project:ID!,$item:ID!,$field:ID!,$option:String!){updateProjectV2ItemFieldValue(input:{projectId:$project,itemId:$item,fieldId:$field,value:{singleSelectOptionId:$option}}){projectV2Item{id}}}`,
				"variables": map[string]any{"project": draft.Place, "item": "{item}", "field": draft.Field, "option": "{column_id}"}}},
		}
	},
}

// fit says what of a choice is no name GitHub gives, so that it could stand for more in a section.
func fit(draft external.SectionDraft) error {
	switch {
	case draft.Address != address:
		return errors.New("the address is not that of GitHub")
	case !repository.MatchString(draft.Owner + "/" + draft.Repository):
		return errors.New("the repository of the project has a name that Reel cannot write in the section")
	case !nodeID.MatchString(draft.Place) || !page.MatchString(draft.Page):
		return errors.New("choose a project of the list")
	case !nodeID.MatchString(draft.Field):
		return errors.New("choose a field of the list")
	case len(draft.Columns) == 0:
		return errors.New("choose the columns")
	}
	return nil
}

func (*Connector) Sample(owner, repository string) external.SectionDraft {
	return external.SectionDraft{Address: address, Owner: owner, Repository: repository, Place: "PVT_1", Page: site + "orgs/" + owner + "/projects/1", Field: "PVTSSF_1",
		Columns: []string{"Todo", "Done"}, IDs: map[string]string{"Todo": "1", "Done": "2"}, Policy: external.Forward, Moves: external.BoardMoves{Merged: "Done"}}
}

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

// Takes says why the token of gh may not go with a section: it may write to every repository of the person, so it goes
// with the requests that a release of Reel wrote and with no other. The columns, and what leads to them, are the team's.
func Takes(what external.Setup) error {
	text := func(c external.Call, name string) string {
		variables, _ := c.Body["variables"].(map[string]any)
		found, _ := variables[name].(string)
		return found
	}
	of := strings.TrimSuffix(strings.TrimPrefix(text(what.Read.Call, "url"), site), "/issues/{issue}")
	draft := external.SectionDraft{Address: what.HTTP.Address, Page: what.HTTP.Page, Columns: what.Columns, IDs: what.IDs,
		Place: text(what.Move, "project"), Field: text(what.Move, "field")}
	draft.Owner, draft.Repository, _ = strings.Cut(of, "/")
	if fit(draft) == nil {
		asks := func(d external.DeclaredBoard) []byte {
			d.Read.None = ""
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
	return errors.New("the token of gh goes only with the requests that Reel's own setup writes, and this section has others: " +
		"set the board up again on the page, or update Reel if a newer one wrote it. With http.auth.from taken out it may ask what it likes, by a token you type")
}

// query asks by GraphQL and reads the data of the answer into into, which keeps what it holds where there is none.
func (c *Connector) query(ctx context.Context, at external.TrackerAt, text string, variables map[string]any, into any) error {
	body, err := json.Marshal(map[string]any{"query": text, "variables": variables})
	if err != nil {
		return httpapi.Unsent("the request cannot be made")
	}
	answer := struct{ Data any }{into}
	_, err = c.ask(ctx, at, external.Request{Method: http.MethodPost, URL: address + "/graphql", Body: body}, &answer)
	return err
}

// ask makes the one request and reads the answer into into.
func (c *Connector) ask(ctx context.Context, at external.TrackerAt, request external.Request, into any) (http.Header, error) {
	header, err := c.HTTP.Read(ctx, address, bearer, request, at.Token, into)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) && e.Right {
		e.Why = noRight("this account")
	}
	return header, err
}
