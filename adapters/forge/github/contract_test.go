package github

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/forge/forgetest"
)

// standing is a GitHub with one repository, for the cases every adapter shares.
type standing struct {
	mu             sync.Mutex
	pulls          []object
	opened, merges int
	lose           bool
	away           string
	// onMerge is what the branch holds by the time the merge arrives.
	onMerge string
	// checksOf is the branch whose workflow run the checks are of, "" for another app's.
	checksOf string
	// unheeded has the next closing answered as done and not made.
	unheeded bool
	// signed is the branch on which a ruleset takes only signed commits.
	signed string
}

func (s *standing) add(branch, from string, open bool, sha string) object {
	n := len(s.pulls) + 1
	state := "closed"
	if open {
		state = "open"
	}
	p := object{"number": n, "state": state, "merged": false, "draft": false, "mergeable_state": "clean",
		"html_url": "https://github.com/owner/name/pull/" + strconv.Itoa(n),
		"head":     object{"ref": branch, "sha": sha, "repo": object{"full_name": from}}, "base": object{"ref": "main"}}
	s.pulls = append(s.pulls, p)
	return p
}

func (s *standing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away != "" {
		http.Redirect(w, r, s.away+r.URL.Path, http.StatusTemporaryRedirect)
		return
	}
	reply := func(status int, v any) {
		if r.Method != http.MethodGet && s.lose {
			s.lose = false
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/repos/owner/name")
	switch {
	case path == "/graphql":
		var asked struct {
			Query     string
			Variables struct {
				Owner, Name string
				Number      int
			}
		}
		json.NewDecoder(r.Body).Decode(&asked)
		if asked.Query == signedQuery {
			reply(200, object{"data": object{"repository": object{"ref": object{"refUpdateRule": object{"requiresSignatures": false}}}}})
			return
		}
		if strings.Contains(asked.Query, "search(") {
			// Nobody is asked here; the numbers are shown.
			numbers := object{"nameWithOwner": "owner/name"}
			var absent []object
			for _, at := range regexp.MustCompile(`(p\d+):pullRequest\(number:(\d+)\)`).FindAllStringSubmatch(asked.Query, -1) {
				if n, _ := strconv.Atoi(at[2]); n <= len(s.pulls) {
					numbers[at[1]] = node(n)
				} else {
					numbers[at[1]], absent = nil, append(absent, object{"type": "NOT_FOUND", "path": []string{"repository", at[1]}})
				}
			}
			reply(200, object{"data": object{"repository": numbers, "s0": found(0, nil), "s1": found(0, nil)}, "errors": absent})
			return
		}
		if v := asked.Variables; v.Owner != "owner" || v.Name != "name" || v.Number < 1 || v.Number > len(s.pulls) {
			reply(200, object{"data": object{"repository": object{"pullRequest": nil}}, "errors": []object{{"type": "NOT_FOUND"}}})
			return
		}
		p := s.pulls[asked.Variables.Number-1]
		reply(200, object{"data": object{"repository": object{"pullRequest": questioned(func(q object) {
			q["headRefName"] = p["head"].(object)["ref"]
			if p["state"] != "open" {
				q["state"], q["closedAt"] = "CLOSED", minute(5)
			}
		})}}})
	case path == "/activity":
		reply(200, []object{})
	case strings.HasPrefix(path, "/rules/branches/"):
		rules := []object{{"type": "deletion"}}
		if s.signed != "" && strings.HasSuffix(path, "/"+s.signed) {
			rules = append(rules, object{"type": "required_signatures"})
		}
		reply(200, rules)
	case path == "":
		reply(200, object{"default_branch": "main", "allow_merge_commit": true, "permissions": object{"push": true}})
	case path == "/pulls" && r.Method == "POST":
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		for _, p := range s.pulls {
			if p["state"] == "open" && p["head"].(object)["ref"] == body["head"] && p["head"].(object)["repo"].(object)["full_name"] == "owner/name" {
				reply(422, object{"message": "A pull request already exists"})
				return
			}
		}
		s.opened++
		reply(201, s.add(body["head"].(string), "owner/name", true, strings.Repeat("ab", 20)))
	case path == "/pulls":
		var found []object
		for _, p := range s.pulls {
			base := r.URL.Query().Get("base")
			if state := r.URL.Query().Get("state"); (state == "all" || state == p["state"]) && (base == "" || base == p["base"].(object)["ref"]) {
				found = append(found, p)
			}
		}
		if page, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil {
			size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
			found = found[min((page-1)*size, len(found)):min(page*size, len(found))]
		}
		reply(200, append([]object{}, found...))
	case strings.HasSuffix(path, "/merge"):
		s.merges++
		n, _ := strconv.Atoi(strings.Split(path, "/")[2])
		p := s.pulls[n-1]
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		if s.onMerge != "" {
			p["head"].(object)["sha"] = s.onMerge
		}
		if body["sha"] != p["head"].(object)["sha"] {
			reply(409, object{"message": "Head branch was modified"})
			return
		}
		p["merged"], p["state"], p["merged_at"] = true, "closed", minute(5)
		reply(200, object{"merged": true})
	case strings.HasSuffix(path, "/commits") && strings.HasPrefix(path, "/pulls/"):
		n, _ := strconv.Atoi(strings.Split(path, "/")[2])
		p := s.pulls[n-1]
		held, ok := p["commits"].([]string)
		if !ok {
			held = []string{p["head"].(object)["sha"].(string)}
		}
		listed := []object{}
		for _, sha := range held {
			listed = append(listed, object{"sha": sha})
		}
		reply(200, listed)
	case strings.HasPrefix(path, "/pulls/") && r.Method == http.MethodPatch:
		n, _ := strconv.Atoi(strings.TrimPrefix(path, "/pulls/"))
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		if n < 1 || n > len(s.pulls) || body["state"] != "closed" {
			reply(422, object{})
			return
		}
		if !s.unheeded {
			s.pulls[n-1]["state"] = "closed"
		}
		reply(200, s.pulls[n-1])
	case strings.HasPrefix(path, "/pulls/"):
		n, _ := strconv.Atoi(strings.TrimPrefix(path, "/pulls/"))
		if n < 1 || n > len(s.pulls) {
			reply(404, object{})
			return
		}
		reply(200, s.pulls[n-1])
	case strings.HasSuffix(path, "/check-runs"):
		one := run("test", "completed", "success", 1, 1, 1)
		if s.checksOf != "" {
			one["app"] = object{"id": 1, "slug": "github-actions"}
		}
		reply(200, object{"total_count": 1, "check_runs": []object{one}})
	case strings.HasSuffix(path, "/statuses"):
		reply(200, []object{})
	case path == "/actions/runs":
		flows := []object{}
		if s.checksOf != "" {
			flows = append(flows, object{"id": 1, "check_suite_id": 1, "workflow_id": 1, "event": "push", "head_branch": s.checksOf,
				"status": "completed", "conclusion": "success", "run_attempt": 1})
		}
		reply(200, object{"total_count": len(flows), "workflow_runs": flows})
	default:
		reply(404, object{})
	}
}

func TestContract(t *testing.T) {
	t.Parallel()
	forgetest.Run(t, func(t *testing.T) forgetest.Stand {
		s := &standing{}
		server := httptest.NewServer(s)
		t.Cleanup(server.Close)
		program, _ := fakeGH(t)
		do := func(change func()) {
			s.mu.Lock()
			defer s.mu.Unlock()
			change()
		}
		head := strings.Repeat("ab", 20)
		stand := forgetest.Stand{
			Forge: &Forge{BaseURL: server.URL, GH: program}, Repository: repo, Account: "first",
			Put: func(branch string, fork, open bool) {
				from := "owner/name"
				if fork {
					from = "stranger/name"
				}
				do(func() { s.add(branch, from, open, head) })
			},
			Into: func(branch, base string, fork bool) {
				from := "owner/name"
				if fork {
					from = "stranger/name"
				}
				do(func() { s.add(branch, from, true, head)["base"] = object{"ref": base} })
			},
			Opened:   func() (n int) { do(func() { n = s.opened }); return },
			Merges:   func() (n int) { do(func() { n = s.merges }); return },
			Lose:     func() { do(func() { s.lose = true }) },
			Redirect: func(to string) { do(func() { s.away = to }) },
			Sign:     func(branch string) { do(func() { s.signed = branch }) },
		}
		do(func() { s.add("work", "owner/name", true, head) })
		// The merge cases start from a pull request, the others from none.
		if !strings.Contains(t.Name(), "merge") {
			do(func() { s.pulls = nil })
		}
		stand.Merging = &forgetest.Merging{Head: head,
			ByHand: func(commits []string, base string) {
				do(func() {
					p := s.pulls[0]
					p["merged"], p["state"], p["merged_at"], p["commits"] = true, "closed", minute(5), commits
					p["head"].(object)["sha"], p["base"].(object)["ref"] = commits[len(commits)-1], base
				})
			},
			ChecksOf:    func(branch string) { do(func() { s.checksOf = branch }) },
			Close:       func() { do(func() { s.pulls[0]["state"] = "closed" }) },
			Move:        func(sha string) { do(func() { s.pulls[0]["head"].(object)["sha"] = sha }) },
			MoveOnMerge: func(sha string) { do(func() { s.onMerge = sha }) },
			Unheeded:    func() { do(func() { s.unheeded = true }) },
			Conflict:    func() { do(func() { s.pulls[0]["mergeable_state"] = "dirty" }) },
		}
		return stand
	})
}
