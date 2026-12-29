// Package youtracktest is a YouTrack for tests. It answers as the public documentation of YouTrack says, read on
// 2026-12-29: no live one was asked, so where the documentation is silent it does what is hardest for Reel.
package youtracktest

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// User is an account, by the token it is known by.
type User struct {
	ID, Login string
	// Creates and Administers are the rights to create a project and to read the settings of one.
	Creates, Administers bool
}

// Value is one value of a state field.
type Value struct {
	Name               string
	Resolved, Archived bool
}

// Field is a custom field of a project, as its settings give it. Type is the $type there.
type Field struct {
	Type, Name string
	Values     []Value
}

// Project is a project with its issues.
type Project struct {
	ID, Name, Short string
	Archived        bool
	By              string
	Fields          []Field
	// Boards are what the template brought.
	Boards int
	// Cards are the values of the issues, by the number and the field. Machine says that a state machine moves them.
	Cards   map[string]map[string]string
	Machine bool
}

// Asked is one request as it came.
type Asked struct {
	Method, URI, Body, Token string
}

// Service is the tracker. Its fields are set before it is served, Under what they are looked at with afterwards.
type Service struct {
	mu       sync.Mutex
	Users    map[string]User
	Projects []*Project
	// Guests are answered as a guest where the token is unknown; else they are refused.
	Guests bool
	// Unnamed leaves the maker of a project out, as the documentation allows.
	Unnamed bool
	// Before is asked with each request; true says that it wrote the answer. After is asked once the request is carried
	// out, and true then says the same.
	Before, After func(w http.ResponseWriter, r *http.Request) bool

	got []Asked
}

// Under looks at the service, or changes it, while no request is answered.
func (s *Service) Under(do func(*Service)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	do(s)
}

// Got are the requests so far whose method and path begin with that.
func (s *Service) Got(begins string) (out []Asked) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.got {
		if strings.HasPrefix(a.Method+" "+a.URI, begins) {
			out = append(out, a)
		}
	}
	return out
}

// templates are what a new project gets, by the name of its template.
var templates = map[string]Project{
	"": {Fields: []Field{{"EnumProjectCustomField", "Priority", []Value{{Name: "Normal"}}}, {"StateProjectCustomField", "State", []Value{
		{Name: "Submitted"}, {Name: "Open"}, {Name: "In Progress"}, {Name: "To be discussed"}, {Name: "Reopened"},
		{Name: "Can't Reproduce", Resolved: true}, {Name: "Duplicate", Resolved: true}, {Name: "Fixed", Resolved: true}, {Name: "Won't fix", Resolved: true},
		{Name: "Incomplete", Resolved: true}, {Name: "Obsolete", Resolved: true}, {Name: "Verified", Resolved: true}}}}},
	"scrum": {Boards: 2, Fields: []Field{{"StateProjectCustomField", "State", []Value{{Name: "Open"}, {Name: "In Progress"}, {Name: "To Verify"},
		{Name: "Done", Resolved: true}, {Name: "Duplicate", Resolved: true}}}}},
	"kanban": {Boards: 1, Fields: []Field{{"StateProjectCustomField", "Stage", []Value{{Name: "Backlog"}, {Name: "Develop"}, {Name: "Review"},
		{Name: "Test"}, {Name: "Staging"}, {Name: "Done", Resolved: true}}}}},
}

// Made is a project as the template makes it.
func Made(id, name, short, template string) *Project {
	p := templates[template]
	p.ID, p.Name, p.Short = id, name, short
	p.Cards = map[string]map[string]string{}
	return &p
}

var digits = regexp.MustCompile(`^[0-9]+$`)

type object = map[string]any

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, Asked{r.Method, r.URL.RequestURI(), string(body), token})
	if s.Before != nil && s.Before(w, r) {
		return
	}
	status, answer := s.answer(r, token, body)
	if s.After != nil && s.After(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status == http.StatusOK {
		answer = only(answer, r.URL.Query().Get("fields"))
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func refused(status int, code string) (int, any) {
	return status, object{"error": code, "error_description": "YOUTRACKS WORD " + code}
}

func (s *Service) answer(r *http.Request, token string, body []byte) (int, any) {
	user, known := s.Users[token]
	if !known && !s.Guests {
		return refused(http.StatusUnauthorized, "Unauthorized")
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/api/")
	if !ok {
		return refused(http.StatusNotFound, "Not Found")
	}
	parts := strings.Split(path, "/")
	switch {
	case r.Method == http.MethodGet && path == "users/me":
		if !known {
			return http.StatusOK, object{"$type": "Me", "id": "1-0", "login": "guest", "guest": true}
		}
		return http.StatusOK, object{"$type": "Me", "id": user.ID, "login": user.Login, "guest": false}
	case !known:
		return refused(http.StatusForbidden, "Forbidden")
	case path == "admin/projects" && r.Method == http.MethodGet:
		return s.list(r)
	case path == "admin/projects" && r.Method == http.MethodPost:
		return s.create(user, r.URL.Query().Get("template"), body)
	case strings.HasPrefix(path, "admin/projects/") && r.Method == http.MethodGet && len(parts) <= 4:
		at := slices.IndexFunc(s.Projects, func(p *Project) bool { return p.ID == parts[2] || strings.EqualFold(p.Short, parts[2]) })
		switch {
		case at < 0:
			return refused(http.StatusNotFound, "Not Found")
		case len(parts) == 3:
			return http.StatusOK, s.shown(s.Projects[at])
		case parts[3] != "customFields":
			return refused(http.StatusNotFound, "Not Found")
		case !user.Administers:
			return refused(http.StatusForbidden, "Forbidden")
		}
		return http.StatusOK, settings(s.Projects[at])
	case parts[0] == "issues" && len(parts) == 2:
		return s.issue(r.Method, parts[1], body)
	}
	return refused(http.StatusNotFound, "Not Found")
}

func (s *Service) shown(p *Project) object {
	out := object{"$type": "Project", "id": p.ID, "name": p.Name, "shortName": p.Short, "archived": p.Archived, "createdBy": object{"$type": "User", "id": p.By}}
	if s.Unnamed || p.By == "" {
		out["createdBy"] = nil
	}
	return out
}

func (s *Service) list(r *http.Request) (int, any) {
	top, err := strconv.Atoi(r.URL.Query().Get("$top"))
	if err != nil {
		top = 42
	}
	search := strings.ToLower(r.URL.Query().Get("query"))
	out := []any{}
	for _, p := range s.Projects {
		if len(out) < top && strings.Contains(strings.ToLower(p.Name+"\n"+p.Short), search) {
			out = append(out, s.shown(p))
		}
	}
	return http.StatusOK, out
}

func (s *Service) create(user User, template string, body []byte) (int, any) {
	var asked struct {
		Name, ShortName string
		Leader          struct{ ID string }
	}
	_, known := templates[template]
	switch {
	case !user.Creates:
		return refused(http.StatusForbidden, "Forbidden")
	case json.Unmarshal(body, &asked) != nil || !known || asked.Name == "" || asked.ShortName == "" || digits.MatchString(asked.ShortName) || asked.Leader.ID == "":
		return refused(http.StatusBadRequest, "invalid_properties")
	case slices.ContainsFunc(s.Projects, func(p *Project) bool { return strings.EqualFold(p.Short, asked.ShortName) }):
		return refused(http.StatusBadRequest, "invalid_properties")
	}
	p := Made("0-"+strconv.Itoa(len(s.Projects)+100), asked.Name, asked.ShortName, template)
	p.By = user.ID
	s.Projects = append(s.Projects, p)
	return http.StatusOK, s.shown(p)
}

func settings(p *Project) []any {
	out := []any{}
	for _, f := range p.Fields {
		values := []any{}
		for i, v := range f.Values {
			values = append(values, object{"$type": "StateBundleElement", "name": v.Name, "ordinal": i, "archived": v.Archived, "isResolved": v.Resolved})
		}
		// In no order of its own: ordinal says it.
		slices.Reverse(values)
		out = append(out, object{"$type": f.Type, "field": object{"$type": "CustomField", "name": f.Name}, "bundle": object{"$type": "StateBundle", "values": values}})
	}
	return out
}

func (s *Service) issue(method, number string, body []byte) (int, any) {
	for _, p := range s.Projects {
		card, ok := p.Cards[number]
		if !ok {
			continue
		}
		kind := "StateIssueCustomField"
		if p.Machine {
			kind = "StateMachineIssueCustomField"
		}
		if method == http.MethodPost {
			var asked struct {
				CustomFields []struct {
					Type  string `json:"$type"`
					Name  string
					Value struct{ Name string }
				}
			}
			if json.Unmarshal(body, &asked) != nil || len(asked.CustomFields) != 1 || asked.CustomFields[0].Type != kind {
				return refused(http.StatusBadRequest, "invalid_type")
			}
			field, value := asked.CustomFields[0].Name, asked.CustomFields[0].Value.Name
			at := slices.IndexFunc(p.Fields, func(f Field) bool { return f.Name == field })
			if at < 0 || !slices.ContainsFunc(p.Fields[at].Values, func(v Value) bool { return v.Name == value }) {
				return refused(http.StatusBadRequest, "invalid_value")
			}
			card[field] = value
		}
		fields := []any{}
		for _, name := range slices.Sorted(maps.Keys(card)) {
			fields = append(fields, object{"$type": kind, "name": name, "value": object{"$type": "StateBundleElement", "name": card[name]}})
		}
		return http.StatusOK, object{"$type": "Issue", "id": "2-1", "customFields": fields}
	}
	return refused(http.StatusNotFound, "Not Found")
}

// only leaves of an answer what was asked for by name, with $type everywhere and the id alone where nothing was named.
func only(v any, fields string) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = only(x, fields)
		}
		return out
	case object:
		if fields == "" {
			fields = "id"
		}
		out := object{"$type": v["$type"]}
		for _, f := range split(fields) {
			name, inner, _ := strings.Cut(f, "(")
			if x, ok := v[name]; ok {
				out[name] = only(x, strings.TrimSuffix(inner, ")"))
			}
		}
		return out
	}
	return v
}

// split cuts a list at the commas that stand in no brackets.
func split(fields string) (out []string) {
	depth, from := 0, 0
	for i, r := range fields {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out, from = append(out, fields[from:i]), i+1
			}
		}
	}
	return append(out, fields[from:])
}
