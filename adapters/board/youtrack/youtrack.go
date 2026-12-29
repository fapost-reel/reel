// Package youtrack sets up a team's board in YouTrack: it lists the projects, reads their columns, makes a project and
// writes the section that adapters/board/httpapi moves the cards by. What it knows of YouTrack is what the public
// documentation said on 2026-12-29; no live one was asked.
package youtrack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/external"
)

// Connector is the port external.Connector. HTTP is the client that moves the cards too, so both keep one distance.
type Connector struct {
	HTTP *httpapi.Board
}

var _ external.Connector = (*Connector)(nil)

// listed is how many projects are shown at once; one more is asked for, which says that there are others.
const listed = 50

var (
	bearer = external.BoardAuth{Header: "Authorization", Prefix: "Bearer "}
	// placeID is the form of the ids YouTrack gives, such as 0-12, and shortID that of the ones Reel asks for: the
	// documentation says of its own only that it is unique and not a number.
	placeID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	shortID   = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,19}$`)
	templates = []string{"", "scrum", "kanban"}
)

// The types of a state field in the settings of a project, and of one in an issue that a state machine moves.
const (
	stateField   = "StateProjectCustomField"
	machineField = "StateMachineIssueCustomField"
)

func (c *Connector) Who(ctx context.Context, address string, token []byte) (external.Asker, error) {
	var me struct {
		ID, Login string
		Guest     bool
	}
	if err := c.get(ctx, address, token, "/api/users/me?fields=id,login,guest", &me); err != nil {
		return external.Asker{}, err
	}
	switch {
	case me.Guest:
		return external.Asker{}, unusable("YouTrack answered as a guest, so it did not take the token")
	case me.ID == "" || strings.TrimSpace(me.Login) == "":
		return external.Asker{}, unusable("YouTrack does not say whose the token is")
	}
	return external.Asker{ID: me.ID, Login: external.Shown(me.Login)}, nil
}

// project is one as YouTrack gives it.
type project struct {
	ID, Name, ShortName string
	Archived            bool
	CreatedBy           *struct{ ID string }
}

func (p project) place() external.TrackerPlace {
	out := external.TrackerPlace{ID: p.ID, Name: external.Shown(p.Name), Short: external.Shown(p.ShortName)}
	if p.CreatedBy != nil {
		out.By = p.CreatedBy.ID
	}
	return out
}

func (c *Connector) Places(ctx context.Context, address string, token []byte, search string) (places []external.TrackerPlace, more bool, err error) {
	path := fmt.Sprintf("/api/admin/projects?fields=id,name,shortName,archived&$top=%d", listed+1)
	if search != "" {
		path += "&query=" + url.QueryEscape(search)
	}
	var all []project
	if err := c.get(ctx, address, token, path, &all); err != nil {
		return nil, false, err
	}
	for _, p := range all[:min(len(all), listed)] {
		if !p.Archived {
			places = append(places, p.place())
		}
	}
	return places, len(all) > listed, nil
}

// value is one value of a state field, in the order that Ordinal says.
type value struct {
	Name                 string
	Ordinal              int
	Archived, IsResolved bool
}

func (c *Connector) Fields(ctx context.Context, address string, token []byte, place string) ([]external.StateField, error) {
	if !placeID.MatchString(place) {
		return nil, unsent("choose a project of the list")
	}
	var all []struct {
		Type   string `json:"$type"`
		Field  struct{ Name string }
		Bundle struct{ Values []value }
	}
	err := c.get(ctx, address, token, "/api/admin/projects/"+place+"/customFields?fields=$type,field(name),bundle(values(name,ordinal,archived,isResolved))&$top=200", &all)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) && (e.Status == http.StatusForbidden || e.Status == http.StatusNotFound) {
		e.Why = fmt.Sprintf("YouTrack does not show you the settings of this project: ask its owner for the right Read Project Full, or write the section by hand (HTTP %d)", e.Status)
	}
	if err != nil {
		return nil, err
	}
	var out []external.StateField
	for _, f := range all {
		if f.Type != stateField {
			continue
		}
		values := f.Bundle.Values
		slices.SortStableFunc(values, func(a, b value) int { return cmp.Compare(a.Ordinal, b.Ordinal) })
		field := external.StateField{Name: external.Shown(f.Field.Name)}
		named := field.Name == f.Field.Name && inSection(field.Name)
		for _, v := range values {
			switch {
			case v.Archived:
			case !named || external.Shown(v.Name) != v.Name || strings.TrimSpace(v.Name) != v.Name || v.Name == "":
				field.Unfit = append(field.Unfit, external.Shown(v.Name))
			default:
				field.Columns = append(field.Columns, external.StateColumn{Name: v.Name, Resolved: v.IsResolved})
			}
		}
		out = append(out, field)
	}
	return out, nil
}

func (c *Connector) Check(draft external.PlaceDraft) error {
	switch {
	case strings.TrimSpace(draft.Name) == "" || external.Shown(draft.Name) != draft.Name:
		return errors.New("a project has a name of up to 100 letters, with none that cannot be seen")
	case !shortID.MatchString(draft.Short):
		return errors.New("a short id is up to 20 capital Latin letters and digits, a letter first, such as BOOK")
	case !slices.Contains(templates, draft.Template):
		return errors.New("choose a template of the list")
	}
	return nil
}

func (c *Connector) Create(ctx context.Context, address string, token []byte, draft external.PlaceDraft) (external.TrackerPlace, error) {
	if err := c.Check(draft); err != nil {
		return external.TrackerPlace{}, unsent(err.Error())
	}
	body, err := json.Marshal(map[string]any{"name": draft.Name, "shortName": draft.Short, "leader": map[string]any{"id": draft.Leader}})
	if err != nil {
		return external.TrackerPlace{}, unsent("the request cannot be made")
	}
	path := "/api/admin/projects?"
	if draft.Template != "" {
		path += "template=" + draft.Template + "&"
	}
	var made project
	err = c.ask(ctx, address, token, external.Request{Method: http.MethodPost, URL: address + path + "fields=" + projectFields, Body: body}, &made)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) {
		switch e.Status {
		case http.StatusForbidden:
			e.Why = "YouTrack does not let you create a project: the token needs the scope YouTrack Administration, and you the right Create Project (HTTP 403)"
		case http.StatusBadRequest:
			e.Why = "YouTrack did not take the name or the short id: a project you do not see may have it (HTTP 400)"
		}
	}
	if err == nil && !placeID.MatchString(made.ID) {
		err = unusable("YouTrack does not say which project it made")
	}
	if err != nil {
		return external.TrackerPlace{}, err
	}
	return made.place(), nil
}

const projectFields = "id,name,shortName,createdBy(id)"

func (c *Connector) Find(ctx context.Context, address string, token []byte, short string) (external.TrackerPlace, bool, error) {
	if !shortID.MatchString(short) {
		return external.TrackerPlace{}, false, unsent("this is no short id of a project")
	}
	var found project
	err := c.get(ctx, address, token, "/api/admin/projects/"+short+"?fields="+projectFields, &found)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) && e.Status == http.StatusNotFound {
		return external.TrackerPlace{}, false, nil
	}
	if err == nil && (!placeID.MatchString(found.ID) || !strings.EqualFold(found.ShortName, short)) {
		err = unusable("YouTrack answered with another project than the one it was asked for")
	}
	if err != nil {
		return external.TrackerPlace{}, false, err
	}
	return found.place(), true, nil
}

func (c *Connector) Try(ctx context.Context, what external.Setup, token []byte, issue string) (string, error) {
	request, err := what.ReadRequest(issue)
	if err != nil {
		return "", unsent("this is no number of an issue")
	}
	var answer any
	if err := c.ask(ctx, what.HTTP.Address, token, request, &answer); err != nil {
		return "", err
	}
	card, _ := answer.(map[string]any)
	fields, _ := card["customFields"].([]any)
	for _, x := range fields {
		field, _ := x.(map[string]any)
		if name, _ := field["name"].(string); field["$type"] == machineField && what.Read.Column == columnIn(name) {
			return "", unusable("a state machine moves the issues of this project, and Reel cannot: YouTrack takes an event there in place of a column")
		}
	}
	column, err := what.Place.In(answer)
	if err != nil {
		return "", unusable("the issue has no column there: " + err.Error())
	}
	return external.Shown(column), nil
}

// columnIn is the place of the column in the answer about an issue.
func columnIn(field string) string { return "customFields[name=" + field + "].value.name" }

// inSection says that a section can name the field: ] ends its place in the answer, and braces are those of a mark.
func inSection(field string) bool { return field != "" && !strings.ContainsAny(field, "]{}") }

func (c *Connector) Section(draft external.SectionDraft) (external.DeclaredBoard, error) {
	if !inSection(draft.Field) {
		return external.DeclaredBoard{}, fmt.Errorf("the field %q cannot be written in the section: its name holds one of ] { }", external.Shown(draft.Field))
	}
	return external.DeclaredBoard{
		HTTP:    &external.BoardHTTP{Address: draft.Address, Auth: bearer, Who: external.Whose{Call: external.Call{Get: "/api/users/me?fields=login"}, Name: "login"}},
		Columns: draft.Columns, Policy: draft.Policy, Moves: draft.Moves,
		Read: external.Reading{Call: external.Call{Get: "/api/issues/{issue}?fields=customFields(name,value(name))"}, Column: columnIn(draft.Field)},
		Move: external.Call{Post: "/api/issues/{issue}", Body: map[string]any{"customFields": []any{map[string]any{
			"$type": "StateIssueCustomField", "name": draft.Field, "value": map[string]any{"name": "{column}"}}}}},
	}, nil
}

func unsent(why string) error { return &external.TrackerError{Why: why} }

// unusable is an answer that was a yes and says nothing Reel can go by.
func unusable(why string) error {
	return &external.TrackerError{Why: why, Status: http.StatusOK, Left: true}
}

func (c *Connector) get(ctx context.Context, address string, token []byte, path string, into any) error {
	return c.ask(ctx, address, token, external.Request{Method: http.MethodGet, URL: address + path}, into)
}

// ask makes the one request and reads the answer into into.
func (c *Connector) ask(ctx context.Context, address string, token []byte, request external.Request, into any) error {
	body, err := c.HTTP.Ask(ctx, address, bearer, request, token)
	if e := (*external.TrackerError)(nil); errors.As(err, &e) {
		// The client speaks of a board that is set up already.
		switch {
		case e.Status >= 300 && e.Status < 400:
			e.Why = fmt.Sprintf("%s sends Reel to another address, where it does not go: type that one (HTTP %d)", address, e.Status)
		case e.Status == http.StatusUnauthorized:
			e.Why = address + " does not take the token (HTTP 401)"
		}
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(body, into) != nil {
		return unusable("what " + address + " answered cannot be read")
	}
	// A token has no sign that JSON writes in another way, so it is found in whatever was read.
	if read, err := json.Marshal(into); err != nil || strings.Contains(string(read), string(token)) {
		return unusable(address + " gave the token back in its answer")
	}
	return nil
}
