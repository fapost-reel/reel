// Package gitlabboardstest is a GitLab for tests, with one project and its boards. It answers as the public documentation
// and the public source of GitLab said on 2026-12-31: no live one was asked, so where they are silent it does what is
// hardest for Reel.
package gitlabboardstest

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

var gitlab = graphqltest.Read(excerpt)

type object = graphqltest.Object

// User is an account, by the token it is known by.
type User struct {
	Login string
	// Scopes are the rights of the token. Rights is the status its question for them is answered with, 200 for 0: a
	// server of an older GitLab knows no such address, and one that is no personal token is refused there.
	Scopes []string
	Rights int
	// Looks says that the person may see the project and change nothing.
	Looks bool
}

// List is one list of a board. Label is the label its cards have, Kind that of the list where it is none of a label.
type List struct {
	ID          int
	Kind, Label string
	// Uncounted says that its cards could not be counted in time.
	Uncounted bool
}

// Board is a board of the project. HidesOpen says that its list Open is taken off it.
type Board struct {
	ID        int
	Name      string
	HidesOpen bool
	Lists     []*List
}

// Issue is an issue of the project, with every label it has.
type Issue struct {
	Closed bool
	Labels []string
}

// Asked is one request as it came.
type Asked struct {
	Method, URI, Body, Token string
}

// Service is GitLab. Its fields are set before it is served, Under what they are looked at with afterwards.
type Service struct {
	mu    sync.Mutex
	Users map[string]User
	// Site is the address it is known by, and Path that of the project. Private says that no user is shown the project.
	Site, Path string
	Private    bool
	// Open is what the list Open is called in the language of the person, Open for "".
	Open   string
	Boards []*Board
	// Issues are by their numbers.
	Issues map[string]*Issue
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

// Got are the requests so far whose address or body holds that.
func (s *Service) Got(holds string) (out []Asked) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.got {
		if strings.Contains(a.URI+" "+a.Body, holds) {
			out = append(out, a)
		}
	}
	return out
}

// Made is a board with the lists every board has and one for each label, whose ids follow that of the board.
func Made(id int, name string, labels ...string) *Board {
	b := &Board{ID: id, Name: name, Lists: []*List{{ID: id*10 + 1, Kind: "backlog"}}}
	for i, l := range labels {
		b.Lists = append(b.Lists, &List{ID: id*10 + 3 + i, Kind: "label", Label: l})
	}
	return &Board{ID: b.ID, Name: b.Name, Lists: append(b.Lists, &List{ID: id*10 + 2, Kind: "closed"})}
}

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
	status, answer := http.StatusOK, any(nil)
	switch at := r.Method + " " + r.URL.Path; {
	case !known:
		status, answer = http.StatusUnauthorized, map[string]any{"message": "GITLABS WORD Unauthorized"}
	case at == "GET /api/v4/user" && !slices.ContainsFunc(user.Scopes, func(s string) bool { return slices.Contains([]string{"api", "read_api", "read_user", "granular"}, s) }):
		status, answer = http.StatusForbidden, map[string]any{"error": "insufficient_scope", "error_description": "GITLABS WORD", "scope": "api read_api read_user"}
	case at == "GET /api/v4/user":
		answer = map[string]any{"id": 7, "username": user.Login, "name": "GITLABS WORD"}
	case at == "GET /api/v4/personal_access_tokens/self" && user.Rights == 0:
		answer = map[string]any{"id": 4, "name": "GITLABS WORD", "active": true, "scopes": user.Scopes}
	case at == "GET /api/v4/personal_access_tokens/self":
		status, answer = user.Rights, map[string]any{"message": "GITLABS WORD"}
	case at == "POST /api/graphql":
		status, answer = s.graphql(user, body)
	default:
		status, answer = http.StatusNotFound, map[string]any{"error": "GITLABS WORD Not Found"}
	}
	if s.After != nil && s.After(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

// refused is an answer that names no type of its error: GitLab gives none.
func refused(why string) map[string]any {
	return map[string]any{"errors": []any{map[string]any{"message": "GITLABS WORD " + why}}}
}

func (s *Service) graphql(user User, body []byte) (status int, answer any) {
	var asked struct {
		Query     string
		Variables map[string]any
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		return http.StatusUnprocessableEntity, refused(err.Error())
	}
	d, err := gitlab.Parse(asked.Query, asked.Variables)
	if err != nil {
		return http.StatusOK, refused(err.Error())
	}
	may := func(scope string) bool { return slices.Contains(user.Scopes, scope) }
	switch fine := may("granular"); {
	case !fine && !may("api") && !may("read_api"):
		return http.StatusUnauthorized, refused("Invalid token")
	case !fine && !may("api") && d.Root == "Mutation":
		return http.StatusOK, refused("The resource that you are attempting to access does not exist or you don't have permission to perform this action")
	}
	defer func() {
		if p := recover(); p != nil {
			why, known := p.(refusal)
			if !known {
				panic(p)
			}
			status, answer = http.StatusOK, refused(string(why))
		}
	}()
	root := object{Kind: "Query", Fields: map[string]any{"project": s.project}}
	if d.Root == "Mutation" {
		root = object{Kind: "Mutation", Fields: map[string]any{"issueMoveList": func(args map[string]any) any { return s.move(user, args["input"].(map[string]any)) }}}
	}
	return http.StatusOK, map[string]any{"data": d.Answer(root, asked.Variables)}
}

type refusal string

// shown says that the project is there and is shown. The path of a project is found whatever case it is written in.
func (s *Service) shown(path any) bool {
	text, _ := path.(string)
	return !s.Private && strings.EqualFold(text, s.Path)
}

func (s *Service) project(args map[string]any) any {
	if !s.shown(args["fullPath"]) {
		return nil
	}
	return object{Kind: "Project", Fields: map[string]any{"id": "gid://gitlab/Project/5", "fullPath": s.Path,
		"board": func(args map[string]any) any {
			if b := s.board(args["id"]); b != nil {
				return s.shows(b)
			}
			return nil
		},
		"boards": func(args map[string]any) any {
			out := []object{}
			for _, b := range s.Boards {
				out = append(out, s.shows(b))
			}
			return page("BoardConnection", out, args)
		}}}
}

// page is a list as it is given without a bound too, of a hundred at the most.
func page(kind string, all []object, args map[string]any) object {
	n := 100
	if first, given := args["first"].(float64); given {
		n = min(n, int(first))
	}
	n = min(n, len(all))
	return object{Kind: kind, Fields: map[string]any{"nodes": all[:n], "pageInfo": object{Kind: "PageInfo", Fields: map[string]any{"hasNextPage": n < len(all)}}}}
}

// board is the one with that global id. Any other text is refused before a board is looked for.
func (s *Service) board(id any) *Board {
	text, _ := id.(string)
	if !strings.HasPrefix(text, "gid://gitlab/Board/") {
		panic(refusal(fmt.Sprintf("%q is not a valid GitLab ID", text)))
	}
	for _, b := range s.Boards {
		if text == fmt.Sprint("gid://gitlab/Board/", b.ID) {
			return b
		}
	}
	return nil
}

func (s *Service) shows(b *Board) object {
	at := fmt.Sprintf("/%s/-/boards/%d", s.Path, b.ID)
	return object{Kind: "Board", Fields: map[string]any{"id": fmt.Sprint("gid://gitlab/Board/", b.ID), "name": b.Name, "webPath": at, "webUrl": s.Site + at,
		"hideBacklogList": b.HidesOpen, "hideClosedList": false,
		"lists": func(args map[string]any) any {
			filters, _ := args["issueFilters"].(map[string]any)
			iids, _ := filters["iids"].([]any)
			out := []object{}
			for i, l := range b.Lists {
				if l.Kind == "backlog" && b.HidesOpen {
					continue
				}
				var count any
				if !l.Uncounted {
					count = s.count(b, l, iids)
				}
				out = append(out, object{Kind: "BoardList", Fields: map[string]any{"id": fmt.Sprint("gid://gitlab/List/", l.ID), "title": s.title(l), "listType": l.Kind, "position": i, "issuesCount": count}})
			}
			return page("BoardListConnection", out, args)
		}}}
}

func (s *Service) title(l *List) string {
	switch {
	case l.Label != "":
		return l.Label
	case l.Kind == "backlog" && s.Open != "":
		return s.Open
	case l.Kind == "backlog":
		return "Open"
	}
	return strings.ToUpper(l.Kind[:1]) + l.Kind[1:]
}

// count is how many of the issues, of all where none is named, stand in the list.
func (s *Service) count(b *Board, l *List, iids []any) (n int) {
	for iid, issue := range s.Issues {
		if len(iids) > 0 && !slices.Contains(iids, any(iid)) {
			continue
		}
		on := func(l *List) bool { return l.Kind == "label" && slices.Contains(issue.Labels, l.Label) }
		in := !issue.Closed && on(l)
		switch l.Kind {
		case "closed":
			in = issue.Closed
		case "backlog":
			in = !issue.Closed && !slices.ContainsFunc(b.Lists, on)
		}
		if in {
			n++
		}
	}
	return n
}

// move does what dragging a card does. The ids of the lists are numbers: one of another form is no list of the board, and
// a list that is not there leaves everything as it was.
func (s *Service) move(user User, input map[string]any) any {
	iid, _ := input["iid"].(string)
	b, issue := s.board(input["boardId"]), s.Issues[iid]
	if b == nil || !s.shown(input["projectPath"]) || issue == nil {
		panic(refusal("The resource that you are attempting to access does not exist"))
	}
	of := func(name string) *List {
		for _, l := range b.Lists {
			if input[name] == fmt.Sprint(l.ID) {
				return l
			}
		}
		return nil
	}
	says := func(errors ...string) object {
		return object{Kind: "IssueMoveListPayload", Fields: map[string]any{"errors": append([]string{}, errors...)}}
	}
	from, to := of("fromListId"), of("toListId")
	if user.Looks || from == nil || to == nil || from == to {
		return says("GITLABS WORD Item could not be moved.")
	}
	gone := func(label string) bool {
		if to.Kind == "label" {
			return label == from.Label
		}
		return slices.ContainsFunc(b.Lists, func(l *List) bool { return l.Label == label })
	}
	issue.Labels = slices.DeleteFunc(slices.Clone(issue.Labels), gone)
	if to.Label != "" && !slices.Contains(issue.Labels, to.Label) {
		issue.Labels = append(issue.Labels, to.Label)
	}
	switch {
	case from.Kind == "closed":
		issue.Closed = false
	case to.Kind == "closed":
		issue.Closed = true
	}
	return says()
}
