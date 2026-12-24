package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	// httpLimit bounds one request with its answer; replyLimit is well over the answers Reel asks
	// for, quoted how much of one an error holds.
	httpLimit  = 30 * time.Second
	replyLimit = 4 << 20
	quoted     = 300
	// A list is read to its end, in this many pages of this size at the most.
	pageSize = 100
	maxPages = 10
	// Developer is the lowest role that may push a branch.
	developer = 30
)

var fullHash = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// session is one call of the port as the account: the token it was verified with, cleared by done.
type session struct {
	r       forge.Repository
	account string
	base    string
	token   []byte
}

func (s *session) done() { clear(s.token) }

// as takes the token for one call of the port and proves that it is the account's.
func (f *Forge) as(ctx context.Context, r forge.Repository, account string) (*session, error) {
	switch {
	case !valid(r):
		return nil, failed(executors.Configuration, "this is no repository of a GitLab")
	case !plainLogin.MatchString(account):
		return nil, noAccount("the account is not a login of GitLab")
	}
	base, err := f.base(r)
	if err != nil {
		return nil, err
	}
	token, err := f.token(ctx, r.Host, account)
	if err != nil {
		return nil, err
	}
	s := &session{r: r, account: account, base: base, token: token}
	var who struct {
		Username string `json:"username"`
	}
	if _, err := s.get(ctx, "/user", &who); err != nil {
		s.done()
		return nil, err
	}
	if !strings.EqualFold(who.Username, account) {
		s.done()
		return nil, noAccount(fmt.Sprintf("glab is signed in to %s as %s, not %s; choose that account, or sign in with: %s%s",
			r.Host, safe([]byte(who.Username), token), account, signInWith, r.Host))
	}
	return s, nil
}

// reply is an answer of the API, already cleared of the token it was asked with.
type reply struct {
	status  int
	header  http.Header
	content []byte
}

// ask makes one request. For one that changes something (anything but GET), an error that leaves
// open whether it took effect is forge.ErrUnknown.
func (s *session) ask(ctx context.Context, method, path string, body any) (reply, error) {
	var none reply
	var content []byte
	if body != nil {
		var err error
		if content, err = json.Marshal(body); err != nil {
			return none, failed(executors.Configuration, err.Error())
		}
	}
	asking, cancel := context.WithTimeout(ctx, httpLimit)
	defer cancel()
	// Until the headers are written nothing can have taken effect.
	var wrote atomic.Bool
	asking = httptrace.WithClientTrace(asking, &httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }})
	req, err := http.NewRequestWithContext(asking, method, s.base+"/api/v4"+path, bytes.NewReader(content))
	if err != nil {
		return none, failed(executors.Configuration, "the request cannot be made")
	}
	// A POST that could be replayed would be sent twice.
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+string(s.token))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	lost := func(why string, cause error) error {
		causes := []error{cause}
		if method != http.MethodGet && wrote.Load() {
			causes = append(causes, forge.ErrUnknown)
		}
		return failed(executors.Network, why, causes...)
	}
	// A redirect is not followed: it could carry the token elsewhere.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return none, lost("GitLab was not reached: "+safe([]byte(err.Error()), s.token), ctx.Err())
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, replyLimit))
	if err != nil {
		return none, lost("the answer of GitLab broke off", ctx.Err())
	}
	if res.StatusCode >= 300 {
		// Cleared while it is whole: cut first, half a secret would not be known for one.
		answer = []byte(safe(oneLine(answer), s.token))
	}
	return reply{res.StatusCode, res.Header, answer}, nil
}

// get reads an answer of the API into out.
func (s *session) get(ctx context.Context, path string, out any) (http.Header, error) {
	res, err := s.ask(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if res.status != http.StatusOK {
		return nil, s.refused(http.MethodGet, res)
	}
	if err := json.Unmarshal(res.content, out); err != nil {
		return nil, failed(executors.Network, "GitLab's answer cannot be read")
	}
	return res.header, nil
}

// project is the path of the repository in the API, which names it by its whole path, escaped.
func (s *session) project() string { return "/projects/" + url.PathEscape(s.r.Owner+"/"+s.r.Name) }

// oneLine is what GitLab said of a failure: its message or error, which may be text or a list.
func oneLine(answer []byte) []byte {
	var said struct {
		Message any `json:"message"`
		Error   any `json:"error"`
	}
	if json.Unmarshal(answer, &said) == nil {
		switch m := said.Message; {
		case m != nil:
			answer = []byte(fmt.Sprint(m))
		case said.Error != nil:
			answer = []byte(fmt.Sprint(said.Error))
		}
	}
	return bytes.Join(bytes.Fields(answer), []byte(" "))
}

// safe is a text that came from outside, fit for an error. The token itself is taken out: an old one,
// or one of a server with a prefix of its own, has no shape to know it by.
func safe(text, token []byte) string {
	text = artifacts.Redact(bytes.ReplaceAll(text, token, []byte("[redacted]")))
	if len(text) > quoted {
		text = text[:quoted]
	}
	return strings.ToValidUTF8(string(bytes.TrimSpace(text)), "")
}

// refused is what an answer that is not the wanted one means.
func (s *session) refused(method string, res reply) error {
	name := s.r.Owner + "/" + s.r.Name
	said := fmt.Sprintf("%d %s", res.status, res.content)
	switch {
	case res.status == http.StatusTooManyRequests:
		return failed(executors.Network, "GitLab asks to wait before the next request: "+said)
	case res.status >= 500:
		var causes []error
		if method != http.MethodGet {
			causes = append(causes, forge.ErrUnknown)
		}
		return failed(executors.Network, "GitLab failed: "+said, causes...)
	case res.status >= 300 && res.status < 400:
		return failed(executors.Configuration, name+" has moved; point origin at its new address")
	case res.status == http.StatusUnauthorized:
		return noAccount("GitLab does not take the token of " + s.account + "; sign in again with: " + signInWith + s.r.Host + ". " + said)
	case res.status == http.StatusForbidden:
		return noAccount(s.account + " is not allowed this on " + name + ": " + said)
	case res.status == http.StatusNotFound:
		return noAccount(s.account + " does not see " + name + "; sign in with an account that may write to it")
	}
	return failed(executors.Validation, "GitLab refused: "+said)
}

// Check proves that the account may write and returns the default branch.
func (f *Forge) Check(ctx context.Context, r forge.Repository, account string) (string, error) {
	s, err := f.as(ctx, r, account)
	if err != nil {
		return "", err
	}
	defer s.done()
	type access struct {
		Level int `json:"access_level"`
	}
	var found struct {
		DefaultBranch string `json:"default_branch"`
		Archived      bool   `json:"archived"`
		Requests      string `json:"merge_requests_access_level"`
		Permissions   struct {
			Project *access `json:"project_access"`
			Group   *access `json:"group_access"`
		} `json:"permissions"`
	}
	if _, err := s.get(ctx, s.project(), &found); err != nil {
		return "", err
	}
	name := r.Owner + "/" + r.Name
	level, told := 0, false
	for _, a := range []*access{found.Permissions.Project, found.Permissions.Group} {
		if a != nil {
			level, told = max(level, a.Level), true
		}
	}
	switch {
	case found.Archived:
		return "", noAccount(name + " is archived and takes no changes")
	case found.Requests == "disabled":
		return "", noAccount(name + " has merge requests turned off")
	// Access through a group above may not be shown: what cannot be told is let through.
	case told && level < developer:
		return "", noAccount(account + " may not write to " + name + "; ask for the role Developer or higher")
	case found.DefaultBranch == "":
		return "", noAccount("GitLab names no default branch of " + name)
	}
	return found.DefaultBranch, nil
}

type request struct {
	IID     int    `json:"iid"`
	URL     string `json:"web_url"`
	State   string `json:"state"`
	SHA     string `json:"sha"`
	Source  string `json:"source_branch"`
	Target  string `json:"target_branch"`
	From    int    `json:"source_project_id"`
	Project int    `json:"target_project_id"`
}

// checked takes a merge request only with an address on the server it was asked of.
func (m request) checked(host string) (forge.PullRequest, error) {
	u, err := url.Parse(m.URL)
	if m.IID < 1 || err != nil || u.Scheme != "https" || u.User != nil || !strings.EqualFold(u.Host, host) {
		return forge.PullRequest{}, errors.New("it has no number or no address on " + host)
	}
	return forge.PullRequest{URL: m.URL, Number: m.IID}, nil
}

// Find returns the open merge request whose source is the branch of this repository.
func (f *Forge) Find(ctx context.Context, r forge.Repository, account, head string) (forge.PullRequest, bool, error) {
	found, err := f.list(ctx, r, account, head, "opened")
	if err != nil || len(found) == 0 {
		return forge.PullRequest{}, false, err
	}
	return found[0], true, nil
}

// All returns every merge request whose source is the branch of this repository.
func (f *Forge) All(ctx context.Context, r forge.Repository, account, head string) ([]forge.PullRequest, error) {
	return f.list(ctx, r, account, head, "all")
}

func (f *Forge) list(ctx context.Context, r forge.Repository, account, head, state string) ([]forge.PullRequest, error) {
	s, err := f.as(ctx, r, account)
	if err != nil {
		return nil, err
	}
	defer s.done()
	query := url.Values{"state": {state}, "source_branch": {head}, "per_page": {strconv.Itoa(pageSize)}}
	var all []forge.PullRequest
	for page := 1; ; page++ {
		query.Set("page", strconv.Itoa(page))
		var found []request
		header, err := s.get(ctx, s.project()+"/merge_requests?"+query.Encode(), &found)
		if err != nil {
			return nil, err
		}
		for _, m := range found {
			// A fork's branch of the same name is listed too.
			if m.Source != head || m.From != m.Project {
				continue
			}
			pr, err := m.checked(r.Host)
			if err != nil {
				return nil, failed(executors.Validation, "GitLab named a merge request: "+err.Error())
			}
			all = append(all, pr)
		}
		// GitLab names the next page, or a full page without the header may not be the last.
		_, told := header["X-Next-Page"]
		if header.Get("X-Next-Page") == "" && (told || len(found) < pageSize) {
			return all, nil
		}
		if page == maxPages {
			return nil, failed(executors.Validation, "the merge requests of the branch cannot all be read: there are too many")
		}
	}
}

// Open opens a merge request.
func (f *Forge) Open(ctx context.Context, r forge.Repository, account string, p forge.NewPullRequest) (forge.PullRequest, error) {
	var none forge.PullRequest
	s, err := f.as(ctx, r, account)
	if err != nil {
		return none, err
	}
	defer s.done()
	res, err := s.ask(ctx, http.MethodPost, s.project()+"/merge_requests",
		map[string]string{"title": p.Title, "description": p.Body, "source_branch": p.Head, "target_branch": p.Base})
	if err != nil {
		return none, err
	}
	if res.status != http.StatusCreated {
		return none, s.refused(http.MethodPost, res)
	}
	var made request
	if err := json.Unmarshal(res.content, &made); err == nil {
		if pr, invalid := made.checked(r.Host); invalid == nil {
			return pr, nil
		}
	}
	// It was made; which one it is, nobody has read.
	return none, failed(executors.Unknown, "GitLab opened a merge request and its answer cannot be read", forge.ErrUnknown)
}

// State says of a merge request that is over how it ended. An open one is refused until Reel reads
// the pipelines of a GitLab, and every other word is asked about again, never taken for closed.
func (f *Forge) State(ctx context.Context, r forge.Repository, account string, number int) (forge.State, error) {
	var none forge.State
	if number < 1 {
		return none, failed(executors.Configuration, "there is no merge request with this number")
	}
	s, err := f.as(ctx, r, account)
	if err != nil {
		return none, err
	}
	defer s.done()
	var m request
	if _, err := s.get(ctx, s.project()+"/merge_requests/"+strconv.Itoa(number), &m); err != nil {
		return none, err
	}
	switch {
	case m.State == "opened":
		return none, notYet
	case m.State != "merged" && m.State != "closed":
		return none, failed(executors.Network, "GitLab has not finished with the merge request: it is "+safe([]byte(m.State), s.token))
	case !fullHash.MatchString(m.SHA):
		return none, failed(executors.Network, "GitLab shows the merge request without its last commit")
	}
	return forge.State{Merged: m.State == "merged", Closed: m.State == "closed", Head: m.SHA, Base: m.Target}, nil
}
