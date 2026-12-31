// Package githubprojectstest is a GitHub for tests, with one repository and the projects of its owner. It answers as the
// public documentation and the public schema of GitHub said on 2026-12-30: no live one was asked, so where they are
// silent it does what is hardest for Reel.
package githubprojectstest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/fapost-reel/reel/adapters/board/graphqltest"
)

//go:embed schema.graphql
var excerpt string

var github = graphqltest.Read(excerpt)

type object = graphqltest.Object

// User is an account, by the token it is known by.
type User struct {
	Login string
	// Scopes are the rights of the token, as X-OAuth-Scopes lists them; Silent leaves that header out.
	Scopes string
	Silent bool
	// Creates is the right to make a project for the owner.
	Creates bool
}

// Option is one value of a field with a single choice.
type Option struct{ ID, Name string }

// Field is a field of a project. Issue says that it is one of the issues of the organization; Text that it holds a text.
type Field struct {
	ID, Name    string
	Issue, Text bool
	Options     []Option
}

// Card is an issue on the board of a project. Values are the names of the options, by the id of the field.
type Card struct {
	ID       string
	Archived bool
	Values   map[string]string
}

// Project is a project of the owner. By is the login of its maker, "" for one whose account is gone.
type Project struct {
	ID, Title, By            string
	Number                   int
	Closed, Template, Locked bool
	// Linked says that it is one of the repository.
	Linked bool
	Fields []Field
	// Cards are by the number of the issue.
	Cards map[string]*Card
}

// Asked is one request as it came.
type Asked struct {
	Method, URI, Body, Token string
}

// Service is GitHub. Its fields are set before it is served, Under what they are looked at with afterwards.
type Service struct {
	mu                sync.Mutex
	Users             map[string]User
	Owner, Repository string
	// Was is the owner and the name the repository had before. GitHub answers to them too, unless it is told not to.
	Was string
	// Person says that the owner is a user and not an organization.
	Person bool
	Issues []string
	// Projects stand in the order they were made in.
	Projects []*Project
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

// Got are the requests so far whose body holds that.
func (s *Service) Got(holds string) (out []Asked) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.got {
		if strings.Contains(a.Body, holds) {
			out = append(out, a)
		}
	}
	return out
}

// Made is a project as GitHub makes it: with the field Status and nothing on the board.
func Made(number int, title, by string) *Project {
	return &Project{ID: fmt.Sprintf("PVT_kwDO%d", number), Title: title, By: by, Number: number, Linked: true, Cards: map[string]*Card{}, Fields: []Field{
		{ID: fmt.Sprintf("PVTF_t%d", number), Name: "Title", Text: true},
		{ID: fmt.Sprintf("PVTSSF_s%d", number), Name: "Status", Options: []Option{{"f75ad846", "Todo"}, {"47e90164", "In Progress"}, {"98236657", "Done"}}}}}
}

// refusal is an error of one type, as an answer of 200 holds it.
type refusal string

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, Asked{r.Method, r.URL.RequestURI(), string(body), token})
	if s.Before != nil && s.Before(w, r) {
		return
	}
	user, known := s.Users[token]
	if known && !user.Silent {
		w.Header().Set("X-OAuth-Scopes", user.Scopes)
	}
	status, answer := http.StatusOK, any(nil)
	switch at := r.Method + " " + r.URL.Path; {
	case !known:
		status, answer = http.StatusUnauthorized, map[string]any{"message": "GITHUBS WORD Bad credentials"}
	case at == "GET /user":
		answer = map[string]any{"login": user.Login, "id": 7, "name": "GITHUBS WORD"}
	case at == "POST /graphql":
		answer = s.graphql(user, body)
	default:
		status, answer = http.StatusNotFound, map[string]any{"message": "GITHUBS WORD Not Found"}
	}
	if s.After != nil && s.After(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

func (s *Service) graphql(user User, body []byte) (answer map[string]any) {
	refused := func(kind, why string) map[string]any {
		return map[string]any{"data": nil, "errors": []any{map[string]any{"type": kind, "message": "GITHUBS WORD " + why}}}
	}
	var asked struct {
		Query     string
		Variables map[string]any
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		return refused("", err.Error())
	}
	d, err := github.Parse(asked.Query, asked.Variables)
	if err != nil {
		return refused("", err.Error())
	}
	scopes := strings.Split(strings.ReplaceAll(user.Scopes, " ", ""), ",")
	if !slices.Contains(scopes, "project") && (d.Root == "Mutation" || !slices.Contains(scopes, "read:project")) && strings.Contains(asked.Query, "roject") {
		return refused("INSUFFICIENT_SCOPES", "Your token has not been granted the required scopes")
	}
	defer func() {
		if p := recover(); p != nil {
			kind, known := p.(refusal)
			if !known {
				panic(p)
			}
			answer = refused(string(kind), "refused")
		}
	}()
	root := object{Kind: "Query", Fields: map[string]any{"resource": s.resource, "repository": s.repository, "repositoryOwner": s.ownerCalled, "node": s.node}}
	if d.Root == "Mutation" {
		root = object{Kind: "Mutation", Fields: map[string]any{
			"createProjectV2":               func(args map[string]any) any { return s.create(user, args["input"].(map[string]any)) },
			"updateProjectV2ItemFieldValue": func(args map[string]any) any { return s.move(args["input"].(map[string]any)) }}}
	}
	return map[string]any{"data": d.Answer(root, asked.Variables)}
}

func (s *Service) site() string { return "https://github.com/" + s.Owner + "/" + s.Repository }

func (s *Service) owner() object {
	kind := "Organization"
	if s.Person {
		kind = "User"
	}
	return object{Kind: kind, Fields: map[string]any{"id": "O_" + s.Owner, "login": s.Owner, "projectsV2": s.list(func(*Project) bool { return true })}}
}

func (s *Service) ownerCalled(args map[string]any) any {
	if args["login"] != s.Owner {
		return nil
	}
	return s.owner()
}

func (s *Service) repository(args map[string]any) any {
	called := fmt.Sprintf("%s/%s", args["owner"], args["name"])
	if called != s.Owner+"/"+s.Repository && (called != s.Was || args["followRenames"] == false) {
		panic(refusal("NOT_FOUND"))
	}
	return object{Kind: "Repository", Fields: map[string]any{"id": "R_" + s.Repository, "owner": s.owner(), "projectsV2": s.list(func(p *Project) bool { return p.Linked })}}
}

// first is how many are asked for: GitHub refuses a list without a bound and one of over a hundred.
func first(args map[string]any) int {
	n, _ := args["first"].(float64)
	if n < 1 || n > 100 {
		panic(refusal("EXCESSIVE_PAGINATION"))
	}
	return int(n)
}

// list gives the newest first, whatever it is ordered by.
func (s *Service) list(of func(*Project) bool) func(map[string]any) any {
	return func(args map[string]any) any {
		find, _ := args["query"].(string)
		found := []object{}
		for _, p := range slices.Backward(s.Projects) {
			if of(p) && strings.Contains(strings.ToLower(p.Title), strings.ToLower(find)) {
				found = append(found, s.project(p))
			}
		}
		n := min(first(args), len(found))
		return object{Kind: "ProjectV2Connection", Fields: map[string]any{"nodes": found[:n], "pageInfo": object{Kind: "PageInfo", Fields: map[string]any{"hasNextPage": n < len(found)}}}}
	}
}

func (s *Service) project(p *Project) object {
	site := "orgs"
	if s.Person {
		site = "users"
	}
	var by any
	if p.By != "" {
		by = object{Kind: "User", Fields: map[string]any{"login": p.By}}
	}
	return object{Kind: "ProjectV2", Fields: map[string]any{"id": p.ID, "title": p.Title, "number": p.Number, "closed": p.Closed, "template": p.Template,
		"viewerCanUpdate": !p.Locked, "creator": by, "url": fmt.Sprintf("https://github.com/%s/%s/projects/%d", site, s.Owner, p.Number),
		"fields": func(args map[string]any) any {
			out := []object{}
			for _, f := range p.Fields[:min(first(args), len(p.Fields))] {
				out = append(out, f.object())
			}
			return object{Kind: "ProjectV2FieldConfigurationConnection", Fields: map[string]any{"nodes": out}}
		}}}
}

func (f Field) object() object {
	if f.Text {
		return object{Kind: "ProjectV2Field", Fields: map[string]any{"id": f.ID, "name": f.Name}}
	}
	options := []object{}
	for _, o := range f.Options {
		options = append(options, object{Kind: "ProjectV2SingleSelectFieldOption", Fields: map[string]any{"id": o.ID, "name": o.Name}})
	}
	return object{Kind: "ProjectV2SingleSelectField", Fields: map[string]any{"id": f.ID, "name": f.Name, "isIssueField": f.Issue, "options": options}}
}

func (s *Service) node(args map[string]any) any {
	for _, p := range s.Projects {
		if p.ID == args["id"] {
			return s.project(p)
		}
	}
	panic(refusal("NOT_FOUND"))
}

func (s *Service) resource(args map[string]any) any {
	number, ours := strings.CutPrefix(args["url"].(string), s.site()+"/issues/")
	if !ours || !slices.Contains(s.Issues, number) {
		return nil
	}
	return object{Kind: "Issue", Fields: map[string]any{"projectItems": func(args map[string]any) any {
		out := []object{}
		for _, p := range s.Projects {
			c := p.Cards[number]
			if c != nil && (!c.Archived || args["includeArchived"] != false) {
				out = append(out, object{Kind: "ProjectV2Item", Fields: map[string]any{"id": c.ID, "project": s.project(p), "fieldValues": func(args map[string]any) any {
					first(args)
					values := []object{{Kind: "ProjectV2ItemFieldTextValue", Fields: map[string]any{"text": "A title", "field": p.Fields[0].object()}}}
					for _, f := range p.Fields {
						if name := c.Values[f.ID]; name != "" {
							values = append(values, object{Kind: "ProjectV2ItemFieldSingleSelectValue", Fields: map[string]any{"name": name, "field": f.object()}})
						}
					}
					return object{Kind: "ProjectV2ItemFieldValueConnection", Fields: map[string]any{"nodes": values}}
				}}})
			}
		}
		return object{Kind: "ProjectV2ItemConnection", Fields: map[string]any{"nodes": out[:min(first(args), len(out))]}}
	}}}
}

func (s *Service) create(user User, input map[string]any) any {
	switch {
	case input["ownerId"] != "O_"+s.Owner || input["repositoryId"] != "R_"+s.Repository:
		panic(refusal("NOT_FOUND"))
	case !user.Creates:
		panic(refusal("FORBIDDEN"))
	}
	p := Made(100+len(s.Projects), input["title"].(string), user.Login)
	s.Projects = append(s.Projects, p)
	return object{Kind: "CreateProjectV2Payload", Fields: map[string]any{"projectV2": s.project(p)}}
}

func (s *Service) move(input map[string]any) any {
	for _, p := range s.Projects {
		for _, c := range p.Cards {
			if p.ID != input["projectId"] || c.ID != input["itemId"] || c.Archived {
				continue
			}
			if p.Locked {
				panic(refusal("FORBIDDEN"))
			}
			for _, f := range p.Fields {
				for _, o := range f.Options {
					if value, _ := input["value"].(map[string]any); f.ID == input["fieldId"] && o.ID == value["singleSelectOptionId"] {
						c.Values[f.ID] = o.Name
						return object{Kind: "UpdateProjectV2ItemFieldValuePayload", Fields: map[string]any{"projectV2Item": object{Kind: "ProjectV2Item", Fields: map[string]any{"id": c.ID}}}}
					}
				}
			}
		}
	}
	panic(refusal("NOT_FOUND"))
}
