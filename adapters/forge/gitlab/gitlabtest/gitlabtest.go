// Package gitlabtest is a GitLab and a glab for tests, no kinder than the real ones: the API and git
// take the account's token alone, the API answers as GitLab documents it, and glab prefers a token of
// the environment or a setting of the repository it is started in, as glab 1.124 does.
package gitlabtest

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// Token has no shape that artifacts.Redact knows: only holding it back keeps it out.
const Token = "tok-LANTERN-held-in-memory-only"

// Request is one the server was sent.
type Request struct{ Method, Path, Authorization string }

// Merge is a merge request of the server's project.
type Merge struct {
	IID                          int
	Source, Target, State, SHA   string
	SourceProject, TargetProject int
	Title, Description, WebURL   string
	// HeadPipeline is the stored one: a push alone leaves that of the commit before.
	HeadPipeline int
	Versions     []Version
	// Commits are those of the merge request, the head alone when nil; MergedAt is when it was merged.
	Commits  []string
	MergedAt string
	// Squash and RemoveSource are what the merge request itself asks for.
	Squash, RemoveSource bool
	// Set replaces fields of what is shown of it; a nil leaves a field out.
	Set map[string]any
	// Squashed and Deleted are what a merge did.
	Squashed, Deleted bool
}

// Server is a GitLab at Host with one project. Its fields are changed under Lock.
type Server struct {
	sync.Mutex
	URL, Host, Project string
	// User is whose the token is.
	User string
	// Repositories holds the project's git repository as <Project>.git; "" serves no git.
	Repositories string
	Info         map[string]any
	Merges       []Merge
	Requests     []Request
	Opened       int
	// MergeCalls counts what asks to merge, Asked holds what each asked for.
	MergeCalls int
	Asked      []map[string]any
	Pipelines  []Pipeline
	// Commits are the parents of the commits the API serves.
	Commits map[string][]string
	// OnMerge is what the branch holds by the time the merge arrives, AnotherCommit the status of
	// that answer, 409 when 0. MayNotMerge is an account that may not. Underway leaves the next
	// merge locked, as one that GitLab has not finished.
	OnMerge               string
	AnotherCommit         int
	MayNotMerge, Underway bool
	minutes               int
	// Lose cuts the answer of the next change after it took effect, Away sends everything elsewhere.
	Lose bool
	Away string
	// Answer, when set, takes a request first and says whether it did.
	Answer func(http.ResponseWriter, *http.Request) bool
	// Unheeded has a closing of a merge request answered as done and not made.
	Unheeded bool
	// Signed has the push rule take only signed commits. Without it there is none, as on a plan that has no rules.
	Signed bool
}

// ProjectID is the number of the server's project.
const ProjectID = 71

// New serves a project of host until the test ends.
func New(t testing.TB, host, project string) *Server {
	s := &Server{Host: host, Project: project, User: "ada", Info: map[string]any{
		"id": ProjectID, "default_branch": "main", "archived": false, "merge_requests_access_level": "enabled",
		"permissions":         map[string]any{"project_access": map[string]any{"access_level": 40}, "group_access": nil},
		"builds_access_level": "enabled", "squash_option": "default_off", "merge_trains_enabled": false,
	}, Commits: map[string][]string{}}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// Add places a merge request.
func (s *Server) Add(source, target, state, sha string, sourceProject int) Merge {
	iid := len(s.Merges) + 1
	m := Merge{IID: iid, Source: source, Target: target, State: state, SHA: sha, SourceProject: sourceProject,
		TargetProject: ProjectID, WebURL: "https://" + s.Host + "/" + s.Project + "/-/merge_requests/" + strconv.Itoa(iid),
		Versions: []Version{{sha, s.Now()}}}
	s.Merges = append(s.Merges, m)
	return m
}

func shown(m Merge) map[string]any {
	out := map[string]any{"id": 9000 + m.IID, "iid": m.IID, "project_id": m.TargetProject, "source_project_id": m.SourceProject,
		"target_project_id": m.TargetProject, "source_branch": m.Source, "target_branch": m.Target, "state": m.State,
		"sha": m.SHA, "title": m.Title, "web_url": m.WebURL, "detailed_merge_status": "mergeable",
		"has_conflicts": false, "draft": false, "squash": m.Squash, "force_remove_source_branch": m.RemoveSource,
		"merged_at": nil}
	if m.MergedAt != "" {
		out["merged_at"] = m.MergedAt
	}
	for name, value := range m.Set {
		if value == nil {
			delete(out, name)
		} else {
			out[name] = value
		}
	}
	return out
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	s.Requests = append(s.Requests, Request{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization")})
	if s.Away != "" {
		http.Redirect(w, r, s.Away+r.URL.Path, http.StatusTemporaryRedirect)
		return
	}
	if s.Answer != nil && s.Answer(w, r) {
		return
	}
	if strings.HasPrefix(r.URL.Path, "/"+s.Project+".git/") && s.Repositories != "" {
		s.git(w, r)
		return
	}
	reply := func(status int, v any) {
		if r.Method != http.MethodGet && s.Lose {
			s.Lose = false
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	no := func(status int, message string) { reply(status, map[string]any{"message": message}) }
	if r.Header.Get("Authorization") != "Bearer "+Token {
		no(401, "401 Unauthorized")
		return
	}
	if r.URL.EscapedPath() == "/api/v4/user" {
		reply(200, map[string]any{"id": 5, "username": s.User})
		return
	}
	project := "/api/v4/projects/" + url.PathEscape(s.Project)
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), project)
	if !ok || path != "" && path[0] != '/' {
		no(404, "404 Project Not Found")
		return
	}
	query := r.URL.Query()
	switch {
	case path == "" && r.Method == http.MethodGet:
		reply(200, s.Info)
	case path == "/merge_requests" && r.Method == http.MethodGet:
		var found []map[string]any
		for _, m := range s.Merges {
			state := query.Get("state")
			if (state == "" || state == "all" || state == m.State) && (query.Get("source_branch") == "" || query.Get("source_branch") == m.Source) &&
				(query.Get("target_branch") == "" || query.Get("target_branch") == m.Target) {
				found = append(found, shown(m))
			}
		}
		if query.Get("order_by") == "created_at" && query.Get("sort") == "desc" {
			slices.Reverse(found)
		}
		reply(200, paged(w, query, found))
	case path == "/merge_requests" && r.Method == http.MethodPost:
		var body struct {
			Source      string `json:"source_branch"`
			Target      string `json:"target_branch"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Source == "" || body.Target == "" || body.Title == "" || len(body.Title) > 255 {
			no(400, "400 Bad request")
			return
		}
		if slices.ContainsFunc(s.Merges, func(m Merge) bool {
			return m.State == "opened" && m.Source == body.Source && m.SourceProject == ProjectID && m.Target == body.Target
		}) {
			reply(409, map[string]any{"message": []string{"Another open merge request already exists for this source branch"}})
			return
		}
		s.Add(body.Source, body.Target, "opened", s.tip(body.Source), ProjectID)
		made := &s.Merges[len(s.Merges)-1]
		made.Title, made.Description = body.Title, body.Description
		s.Opened++
		reply(201, shown(*made))
	case strings.HasPrefix(path, "/merge_requests/"):
		rest, sub, _ := strings.Cut(strings.TrimPrefix(path, "/merge_requests/"), "/")
		iid, _ := strconv.Atoi(rest)
		if iid < 1 || iid > len(s.Merges) || r.Method == http.MethodGet && sub == "merge" ||
			r.Method != http.MethodGet && sub != "merge" && !(r.Method == http.MethodPut && sub == "") {
			no(404, "404 Not found")
			return
		}
		m := &s.Merges[iid-1]
		switch sub {
		case "":
			if r.Method == http.MethodPut {
				var body struct {
					Event string `json:"state_event"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Event != "close" {
					no(400, "400 Bad request")
					return
				}
				if !s.Unheeded {
					m.State = "closed"
				}
			}
			reply(200, s.one(*m))
		case "pipelines":
			if s.Info["builds_access_level"] == "disabled" {
				no(403, "403 Forbidden")
				return
			}
			reply(200, paged(w, query, s.ofMerge(*m)))
		case "versions":
			var found []map[string]any
			for i, v := range slices.Backward(m.Versions) {
				found = append(found, map[string]any{"id": i + 1, "head_commit_sha": v.SHA, "created_at": v.Created})
			}
			reply(200, paged(w, query, found))
		case "commits":
			held := m.Commits
			if held == nil {
				held = []string{m.SHA}
			}
			var found []map[string]any
			for _, sha := range slices.Backward(held) {
				found = append(found, map[string]any{"id": sha})
			}
			reply(200, paged(w, query, found))
		case "merge":
			s.merge(r, m, reply, no)
		default:
			no(404, "404 Not Found")
		}
	case strings.HasPrefix(path, "/pipelines") && r.Method == http.MethodGet:
		if s.Info["builds_access_level"] == "disabled" {
			no(403, "403 Forbidden")
			return
		}
		if path == "/pipelines" {
			reply(200, paged(w, query, s.ofCommit(query.Get("sha"), query.Get("source"))))
			return
		}
		rest, ok := strings.CutSuffix(strings.TrimPrefix(path, "/pipelines/"), "/jobs")
		id, _ := strconv.Atoi(rest)
		at := slices.IndexFunc(s.Pipelines, func(p Pipeline) bool { return p.ID == id })
		if !ok || at < 0 {
			no(404, "404 Not found")
			return
		}
		reply(200, paged(w, query, jobs(s.Pipelines[at], query["scope[]"])))
	case path == "/push_rule" && s.Signed && r.Method == http.MethodGet:
		reply(200, map[string]any{"id": 1, "project_id": ProjectID, "reject_unsigned_commits": true})
	case strings.HasPrefix(path, "/repository/commits/") && r.Method == http.MethodGet:
		sha := strings.TrimPrefix(path, "/repository/commits/")
		parents, ok := s.Commits[sha]
		if !ok {
			no(404, "404 Commit Not Found")
			return
		}
		reply(200, map[string]any{"id": sha, "parent_ids": parents})
	default:
		no(404, "404 Not Found")
	}
}

// tip is the commit a branch of the served repository holds, a made-up one where none is served.
func (s *Server) tip(branch string) string {
	if s.Repositories != "" {
		c := exec.Command("git", "--git-dir", filepath.Join(s.Repositories, s.Project+".git"), "rev-parse", "--verify", "refs/heads/"+branch)
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := c.Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return strings.Repeat("ab", 20)
}

// git serves the project over https as GitLab does: a personal token is the password of any name.
func (s *Server) git(w http.ResponseWriter, r *http.Request) {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Basic ")
	decoded, _ := base64.StdEncoding.DecodeString(given)
	if name, password, _ := strings.Cut(string(decoded), ":"); name == "" || password != Token {
		w.Header().Set("WWW-Authenticate", `Basic realm="GitLab"`)
		w.WriteHeader(401)
		return
	}
	backend, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		w.WriteHeader(500)
		return
	}
	(&cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(backend)), "git-http-backend"), Env: []string{
		"GIT_PROJECT_ROOT=" + s.Repositories, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=" + s.User, "PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
	}}).ServeHTTP(w, r)
}

// Glab is a fake glab. It knows one host; who is signed in there is read from the files of Dir, or of
// $GLAB_CONFIG_DIR where that is set.
type Glab struct {
	Program, Dir string
	t            testing.TB
}

// NewGlab writes a glab signed in to host as user with the token.
func NewGlab(t testing.TB, host, user string) *Glab {
	dir := t.TempDir()
	g := &Glab{Program: filepath.Join(dir, "glab it's"), Dir: dir, t: t}
	g.Set("host", host)
	g.Set("user", user)
	g.Set("token", Token)
	log := filepath.Join(dir, "log")
	script := `#!/bin/sh
{ echo "args: $*"; echo "cwd: $(pwd -P)"; /usr/bin/env; } >> '` + log + `'
dir='` + dir + `'
[ -n "$GLAB_CONFIG_DIR" ] && dir=$GLAB_CONFIG_DIR
# The shell reads by itself: this program is started again and again, and each cat is one more start.
read_() { [ -f "$dir/$1" ] || return 0; line=; IFS= read -r line < "$dir/$1"; printf '%s\n' "$line"; }
token=$(read_ token); user=$(read_ user)
# As the real one, which looks into the repository it is started in and prefers the environment.
[ -f "$PWD/.git/glab-cli/config.yml" ] && token=token-of-the-repository
[ -n "$OAUTH_TOKEN" ] && token=$OAUTH_TOKEN
[ -n "$GITLAB_ACCESS_TOKEN" ] && token=$GITLAB_ACCESS_TOKEN
[ -n "$GITLAB_TOKEN" ] && token=$GITLAB_TOKEN
case "$1 $2 $3" in
"config get user") [ "$4 $5" = "--host $(read_ host)" ] && echo "$user"; exit 0 ;;
"config get is_oauth2") [ "$4 $5" = "--host $(read_ host)" ] && read_ oauth; exit 0 ;;
"auth git-credential get")
	# A glab that fails may say anything, the token among it.
	[ -n "$(read_ broken)" ] && { echo "glab: failed with $token" >&2; exit 1; }
	input=$(cat)
	echo "$input" | grep -qx "protocol=https" || exit 1
	echo "$input" | grep -qx "host=$(read_ host)" || exit 1
	[ -n "$user" ] || { echo "glab: not signed in" >&2; exit 1; }
	printf 'capability[]=authtype\nusername=%s\npassword=%s\n' "$user" "$token" ;;
*) echo "unknown command $* $token" >&2; exit 1 ;;
esac
`
	// No other test may fork meanwhile: its child would hold the file open for writing.
	syscall.ForkLock.RLock()
	err := os.WriteFile(g.Program, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// Set writes a setting of the signed-in host: host, user, token or oauth.
func (g *Glab) Set(name, value string) {
	if err := os.WriteFile(filepath.Join(g.Dir, name), []byte(value+"\n"), 0o600); err != nil {
		g.t.Error(err)
	}
}

// Seen is what glab was told, with what around it.
func (g *Glab) Seen() string {
	b, _ := os.ReadFile(filepath.Join(g.Dir, "log"))
	return string(b)
}
