// Package github implements forge.Forge for github.com.
//
// Reel asks GitHub itself. The account's token comes from gh, through a pipe, each time one is
// needed, and goes nowhere but into that request: never into an argument, an environment, a file or
// an error. The account gh has active is neither used nor changed.
package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Kind marks the repositories this adapter read.
const Kind = "github"

const (
	host = "github.com"
	// sshHost is where GitHub takes ssh on port 443, for networks that close port 22.
	sshHost = "ssh.github.com"
	api     = "https://api.github.com"
	// sshLimit bounds one question to ssh about an alias.
	sshLimit = 5 * time.Second
	// ghLimit bounds one call of gh, httpLimit one request with its answer.
	ghLimit   = 30 * time.Second
	httpLimit = 30 * time.Second
	// replyLimit is well over the answers Reel asks for, quoted how much of one an error holds.
	replyLimit = 4 << 20
	quoted     = 300
)

var (
	// A login or a name that passes may stand in a shell command and in a path of the API.
	plainLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	plainName  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	// A host that passes is no option of ssh.
	plainHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// Forge implements forge.Forge. Its zero value asks github.com with the gh of PATH.
type Forge struct {
	// BaseURL is where the API is, https://api.github.com when empty. Plain http is taken for this
	// machine only.
	BaseURL string
	// GH is the gh program, "gh" when empty.
	GH string
	// SSH is the ssh program, asked which host an alias of the person's stands for, "ssh" when empty.
	SSH string
	// limit is ghLimit and sshLimit but in a test.
	limit time.Duration
}

// errSilent is a gh that did not answer in time, which the next call may well not meet: it is no
// fault of the login or of the setup.
var errSilent = errors.New("gh did not answer")

var _ forge.Forge = (*Forge)(nil)

// failure is an error that knows why an attempt that met it failed.
type failure struct {
	kind    executors.ErrorKind
	message string
	causes  []error
}

func (f *failure) Error() string   { return "github: " + f.message }
func (f *failure) Unwrap() []error { return f.causes }

// Fault is read by executors.FailureOf.
func (f *failure) Fault() executors.Failure {
	return executors.Failure{Kind: f.kind, Message: f.Error()}
}

func failed(kind executors.ErrorKind, message string, causes ...error) error {
	return &failure{kind, message, causes}
}

func noAccount(message string) error {
	return failed(executors.Authentication, message, forge.ErrAccount)
}

// Parse reads the https and ssh addresses of github.com, ssh.github.com and an alias of the
// person's ssh that stands for one of them included, and drops any name and password in them.
func (f *Forge) Parse(_ context.Context, remote string) (forge.Repository, bool, error) {
	r, ok := f.parse(remote)
	return r, ok, nil
}

// Words are GitHub's own.
func (*Forge) Words(forge.Repository) forge.Words {
	return forge.Words{Service: "GitHub", Request: "pull request", SignIn: "gh auth login"}
}

// Owns takes an address whose first two parts are the repository, in whatever case.
func (*Forge) Owns(r forge.Repository, address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	owner, rest, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	name, _, _ := strings.Cut(rest, "/")
	return strings.EqualFold(u.Host, r.Host) && strings.EqualFold(owner, r.Owner) &&
		strings.EqualFold(strings.TrimSuffix(name, ".git"), strings.TrimSuffix(r.Name, ".git"))
}

// Defuse leaves the text: what every forge acts on is broken where the text is written.
func (*Forge) Defuse(_ forge.Repository, text string) string { return text }

func (f *Forge) parse(remote string) (forge.Repository, bool) {
	var none forge.Repository
	// other is a host that is not GitHub's by its name, and alias that name.
	var alias, path string
	var other bool
	githubs := func(name string) bool { return strings.EqualFold(name, host) || strings.EqualFold(name, sshHost) }
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return none, false
		}
		switch u.Scheme {
		case "https":
			if !strings.EqualFold(u.Host, host) {
				return none, false
			}
		case "ssh":
			switch name := u.Hostname(); {
			case !githubs(name):
				alias, other = name, true
			case strings.EqualFold(u.Host, host), strings.EqualFold(name, sshHost) && (u.Port() == "" || u.Port() == "443"):
				if _, password := u.User.Password(); u.User.Username() != "git" || password {
					return none, false
				}
			default:
				return none, false
			}
		default:
			return none, false
		}
		path = strings.TrimPrefix(u.Path, "/")
	} else {
		// The form of scp, [user@]host:path, which a path of this disk is not.
		at, rest, ok := strings.Cut(remote, ":")
		if !ok || strings.Contains(at, "/") {
			return none, false
		}
		user, name := "", at
		if i := strings.LastIndex(at, "@"); i >= 0 {
			user, name = at[:i], at[i+1:]
		}
		switch {
		case !githubs(name):
			alias, other = name, true
		case !strings.EqualFold(user, "git"):
			return none, false
		}
		path = rest
	}
	owner, name, _ := strings.Cut(strings.TrimSuffix(path, "/"), "/")
	r := forge.Repository{Host: host, Owner: owner, Name: strings.TrimSuffix(name, ".git"), Kind: Kind}
	// Asked last: ssh is started only for what would else be a repository.
	if !valid(r) || other && !f.standsForGitHub(alias) {
		return none, false
	}
	return r, true
}

// standsForGitHub asks ssh which host it would reach by the name.
func (f *Forge) standsForGitHub(alias string) bool {
	if !plainHost.MatchString(alias) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmp.Or(f.limit, sshLimit))
	defer cancel()
	cmd := exec.CommandContext(ctx, cmp.Or(f.SSH, "ssh"), "-G", alias)
	cmd.Env, cmd.WaitDelay = own("HOME", "PATH", "USER", "LANG"), time.Second
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "hostname "); ok {
			return strings.EqualFold(name, host) || strings.EqualFold(name, sshHost)
		}
	}
	return false
}

func valid(r forge.Repository) bool {
	return r.Host == host && plainLogin.MatchString(r.Owner) && plainName.MatchString(r.Name) && r.Name != "." && r.Name != ".."
}

func (f *Forge) program() string {
	name := f.GH
	if name == "" {
		name = "gh"
	}
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}

// environment is what gh needs to find the person's accounts. Above all it holds no token: one
// would be used in place of the named account's.
func environment() []string {
	return append(own("HOME", "PATH", "USER", "LANG", "GH_CONFIG_DIR", "XDG_CONFIG_HOME",
		"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"),
		"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
}

// own are those of this process's variables that a child is given.
func own(names ...string) (env []string) {
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// gh runs gh and reads its output into out, which is the caller's to clear. What gh said on a
// failure goes into no error.
func (f *Forge) gh(ctx context.Context, out []byte, args ...string) (int, error) {
	asking, cancel := context.WithTimeout(ctx, cmp.Or(f.limit, ghLimit))
	defer cancel()
	cmd := exec.CommandContext(asking, f.program(), args...)
	// At the root, as glab: in a repository it would run git there, whatever that repository configures.
	cmd.Env, cmd.Dir, cmd.WaitDelay = environment(), "/", time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("gh cannot be run: %w", err)
	}
	// A child of gh may hold the output open after it, so the bound ends the reading too.
	stop := context.AfterFunc(asking, func() { _ = pipe.Close() })
	defer stop()
	n, readErr := io.ReadFull(pipe, out)
	if n == len(out) {
		cancel()
		_ = cmd.Wait()
		return 0, errors.New("gh said more than an answer holds")
	}
	err = cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case asking.Err() != nil:
		return 0, fmt.Errorf("%w in %s", errSilent, cmp.Or(f.limit, ghLimit))
	case err != nil:
		return 0, err
	case !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF):
		return 0, readErr
	}
	return n, nil
}

// Accounts are the logins gh holds, those it cannot prove right now included. gh asks the host
// about each of them; the structured output holds no token.
func (f *Forge) Accounts(ctx context.Context, r forge.Repository) ([]string, error) {
	if r.Host != host {
		return nil, noAccount("only accounts of " + host + " are known")
	}
	out := make([]byte, 64<<10)
	n, err := f.gh(ctx, out, "auth", "status", "--hostname", host, "--json", "hosts")
	if errors.Is(err, errSilent) {
		return nil, failed(executors.Network, err.Error(), err)
	}
	if err != nil {
		return nil, failed(executors.Configuration, "gh does not list its accounts; a newer gh may be needed (gh auth status --json)", err)
	}
	var status struct {
		Hosts map[string][]struct {
			Login string `json:"login"`
		} `json:"hosts"`
	}
	if err := json.Unmarshal(out[:n], &status); err != nil {
		return nil, failed(executors.Configuration, "gh lists its accounts in a form of its own")
	}
	var logins []string
	for _, a := range status.Hosts[host] {
		if plainLogin.MatchString(a.Login) {
			logins = append(logins, a.Login)
		}
	}
	slices.Sort(logins)
	return logins, nil
}

// token is the named account's, for the caller to clear.
func (f *Forge) token(ctx context.Context, account string) ([]byte, error) {
	out := make([]byte, 4<<10)
	n, err := f.gh(ctx, out, "auth", "token", "--hostname", host, "--user", account)
	token := bytes.TrimSpace(out[:n])
	if ctx.Err() != nil {
		return nil, failed(executors.Cancelled, "asking gh was cancelled", ctx.Err())
	}
	if errors.Is(err, errSilent) {
		clear(out)
		return nil, failed(executors.Network, err.Error(), err)
	}
	if err != nil || len(token) == 0 || bytes.ContainsAny(token, " \r\n") {
		clear(out)
		return nil, noAccount("gh gives no token for " + account + "; sign it in with: gh auth login")
	}
	return token, nil
}

// BoardToken is the account's token for a board on the same host, for the caller to clear. No account is the only one
// that gh holds.
func (f *Forge) BoardToken(ctx context.Context, account string) ([]byte, error) {
	if account == "" {
		logins, err := f.Accounts(ctx, forge.Repository{Host: host})
		switch {
		case err != nil:
			return nil, err
		case len(logins) == 0:
			return nil, noAccount("gh holds no account of " + host + "; sign in with: gh auth login")
		case len(logins) > 1:
			return nil, noAccount("gh holds several accounts, " + strings.Join(logins, ", ") + ": choose the one of this project in its settings")
		}
		account = logins[0]
	}
	if !plainLogin.MatchString(account) {
		return nil, noAccount("the account is not a login of " + host)
	}
	return f.token(ctx, account)
}

// held is the key of an account's token in the context of a call that makes several requests.
type held string

// once has the requests of one call share a token, so that gh is started once for all of them. The
// token is cleared by done, at the end of the call.
func (f *Forge) once(ctx context.Context, account string) (shared context.Context, done func(), err error) {
	if !plainLogin.MatchString(account) {
		return ctx, func() {}, noAccount("the account is not a login of " + host)
	}
	token, err := f.token(ctx, account)
	if err != nil {
		return ctx, func() {}, err
	}
	return context.WithValue(ctx, held(account), token), func() { clear(token) }, nil
}

// reply is an answer of the API, already cleared of the token it was asked with.
type reply struct {
	status  int
	header  http.Header
	content []byte
	// message is what GitHub said of a failure, on one line.
	message string
}

// ask makes one request as the account. For one that changes something (anything but GET), an
// error that leaves open whether it took effect is forge.ErrUnknown.
func (f *Forge) ask(ctx context.Context, r forge.Repository, account, method, path string, body any) (reply, error) {
	return f.send(ctx, r, account, method, "/repos/"+r.Owner+"/"+r.Name+path, method == http.MethodGet, body)
}

// send makes one request to a path of the API. reads says that it changes nothing, whatever its method.
func (f *Forge) send(ctx context.Context, r forge.Repository, account, method, path string, reads bool, body any) (reply, error) {
	var none reply
	switch {
	case !valid(r):
		return none, failed(executors.Configuration, "this is no repository of "+host)
	case !plainLogin.MatchString(account):
		return none, noAccount("the account is not a login of " + host)
	}
	base := f.BaseURL
	if base == "" {
		base = api
	}
	at, err := url.Parse(base)
	if err != nil || at.User != nil || at.Host == "" || at.Scheme != "https" && !(at.Scheme == "http" && loopback(at.Hostname())) {
		return none, failed(executors.Configuration, "the address of the API is not https")
	}
	var content []byte
	if body != nil {
		if content, err = json.Marshal(body); err != nil {
			return none, failed(executors.Configuration, err.Error())
		}
	}

	asking, cancel := context.WithTimeout(ctx, httpLimit)
	defer cancel()
	// Until the headers are written nothing can have taken effect.
	var wrote atomic.Bool
	asking = httptrace.WithClientTrace(asking, &httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }})
	req, err := http.NewRequestWithContext(asking, method, strings.TrimSuffix(base, "/")+path, bytes.NewReader(content))
	if err != nil {
		return none, failed(executors.Configuration, "the request cannot be made")
	}
	// A POST that could be replayed would be sent twice.
	req.GetBody = nil
	token, ok := ctx.Value(held(account)).([]byte)
	if !ok {
		if token, err = f.token(ctx, account); err != nil {
			return none, err
		}
		defer clear(token)
	}
	req.Header.Set("Authorization", "Bearer "+string(token))
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	lost := func(why string, cause error) error {
		causes := []error{cause}
		if !reads && wrote.Load() {
			causes = append(causes, forge.ErrUnknown)
		}
		return failed(executors.Network, why, causes...)
	}
	// A redirect is not followed: it could carry the token elsewhere.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return none, lost("GitHub was not reached: "+safe([]byte(err.Error()), token), ctx.Err())
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, replyLimit))
	if err != nil {
		return none, lost("the answer of GitHub broke off", ctx.Err())
	}
	out := reply{status: res.StatusCode, header: res.Header, content: answer}
	if res.StatusCode >= 300 {
		out.message = safe(oneLine(answer), token)
		out.content = []byte(safe(answer, token))
	}
	return out, nil
}

func loopback(name string) bool {
	ip := net.ParseIP(name)
	return name == "localhost" || ip != nil && ip.IsLoopback()
}

// safe is a text that came from outside, fit for an error.
func safe(text, token []byte) string {
	text = artifacts.Redact(bytes.ReplaceAll(text, token, []byte("[redacted]")))
	cut := ""
	if len(text) > quoted {
		text, cut = text[:quoted], "…"
	}
	return strings.ToValidUTF8(string(bytes.TrimSpace(text)), "") + cut
}

// oneLine is the message of a failed answer, taken while the answer is whole: cut first, it could
// not be read, and half a secret would not be known for one.
func oneLine(answer []byte) []byte {
	var said struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(answer, &said); err == nil && said.Message != "" {
		answer = []byte(said.Message)
	}
	return bytes.Join(bytes.Fields(answer), []byte(" "))
}

// refused is what an answer that is not the wanted one means.
func refused(r forge.Repository, account string, method string, res reply) error {
	name := r.Owner + "/" + r.Name
	said := fmt.Sprintf("%d %s", res.status, res.content)
	limited := res.status == http.StatusTooManyRequests ||
		res.status == http.StatusForbidden && (res.header.Get("Retry-After") != "" || res.header.Get("X-RateLimit-Remaining") == "0")
	switch {
	case limited:
		return failed(executors.Network, "GitHub asks to wait before the next request: "+said)
	case res.status >= 500:
		var causes []error
		if method != http.MethodGet {
			causes = append(causes, forge.ErrUnknown)
		}
		return failed(executors.Network, "GitHub failed: "+said, causes...)
	case res.status >= 300 && res.status < 400:
		return failed(executors.Configuration, name+" has moved; point origin at its new address")
	case res.status == http.StatusUnauthorized:
		return noAccount("GitHub does not take the token of " + account + "; sign it in again with: gh auth login. " + said)
	case res.status == http.StatusForbidden:
		return noAccount(account + " is not allowed this on " + name + ": " + said)
	case res.status == http.StatusNotFound:
		return noAccount(account + " does not see " + name + "; choose an account that may write to it")
	}
	return failed(executors.Validation, "GitHub refused: "+said)
}

// Check proves that the account may write and returns the default branch.
func (f *Forge) Check(ctx context.Context, r forge.Repository, account string) (string, error) {
	res, err := f.ask(ctx, r, account, http.MethodGet, "", nil)
	if err != nil {
		return "", err
	}
	if res.status != http.StatusOK {
		return "", refused(r, account, http.MethodGet, res)
	}
	var found struct {
		DefaultBranch string `json:"default_branch"`
		Archived      bool   `json:"archived"`
		Permissions   struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(res.content, &found); err != nil {
		return "", failed(executors.Network, "GitHub's answer about the repository cannot be read")
	}
	switch {
	case found.Archived:
		return "", noAccount(r.Owner + "/" + r.Name + " is archived and takes no changes")
	case !found.Permissions.Push:
		return "", noAccount(account + " may not write to " + r.Owner + "/" + r.Name + "; choose another account or ask for write access")
	case found.DefaultBranch == "":
		return "", failed(executors.Validation, "GitHub names no default branch")
	}
	return found.DefaultBranch, nil
}

// CheckRuns is GitHub's answer about the runs of the checks of one name on a commit or a branch, as
// it came: whoever asks judges it. Reel's build asks it; it is not of the port.
func (f *Forge) CheckRuns(ctx context.Context, r forge.Repository, account, ref, name string) (json.RawMessage, error) {
	var answer json.RawMessage
	err := f.get(ctx, r, account, "/commits/"+url.PathEscape(ref)+"/check-runs?check_name="+url.QueryEscape(name)+"&per_page=100", &answer)
	return answer, err
}

// Remote is the https address, and settings by which git asks gh for the account's token. The
// helpers git has, the person's keychain among them, are taken off first: none of them is asked,
// and none is told to keep the token.
func (f *Forge) Remote(r forge.Repository, account string) (string, []string) {
	address := "https://" + host + "/" + r.Owner + "/" + r.Name + ".git"
	key := "credential.https://" + host + ".helper="
	settings := []string{"-c", key}
	// An account that is no login gets no helper: the push then fails for want of a token.
	if plainLogin.MatchString(account) {
		program := "'" + strings.ReplaceAll(f.program(), "'", `'\''`) + "'"
		// The token passes from gh to git through pipes; echo is the shell's own, so it stands in
		// no process's arguments.
		helper := `!f() { test "$1" = get || return 0; ` +
			`unset GH_TOKEN GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN GH_DEBUG; ` +
			`t=$(` + program + ` auth token --hostname ` + host + ` --user ` + account + `) && test -n "$t" || return 1; ` +
			`echo username=` + account + `; echo "password=$t"; }; f`
		settings = append(settings, "-c", key+helper)
	}
	return address, settings
}

type pull struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
	Head   struct {
		Ref  string `json:"ref"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// checked takes a pull request only with an address of this host.
func (p pull) checked() (forge.PullRequest, error) {
	if p.Number < 1 || !strings.HasPrefix(p.URL, "https://"+host+"/") {
		return forge.PullRequest{}, errors.New("it has no number or no address")
	}
	return forge.PullRequest{URL: p.URL, Number: p.Number}, nil
}

// Find returns the open pull request whose head is the branch of this repository.
func (f *Forge) Find(ctx context.Context, r forge.Repository, account, head string) (forge.PullRequest, bool, error) {
	found, err := f.list(ctx, r, account, head, "open", 1)
	if err != nil || len(found) == 0 {
		return forge.PullRequest{}, false, err
	}
	return found[0], true, nil
}

// All returns every pull request whose head is the branch of this repository.
func (f *Forge) All(ctx context.Context, r forge.Repository, account, head string) ([]forge.PullRequest, error) {
	return f.list(ctx, r, account, head, "all", 100)
}

// list is the pull requests of a branch that stand as state says, at most so many of them.
func (f *Forge) list(ctx context.Context, r forge.Repository, account, head, state string, most int) ([]forge.PullRequest, error) {
	query := url.Values{"state": {state}, "head": {r.Owner + ":" + head}, "per_page": {strconv.Itoa(100)}}
	res, err := f.ask(ctx, r, account, http.MethodGet, "/pulls?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if res.status != http.StatusOK {
		return nil, refused(r, account, http.MethodGet, res)
	}
	var found []pull
	// null is no list, and it must not read as none.
	if err := json.Unmarshal(res.content, &found); err != nil || found == nil {
		return nil, failed(executors.Network, "GitHub's list of pull requests cannot be read")
	}
	var all []forge.PullRequest
	for _, p := range found {
		// GitHub passes over a filter it cannot read and lists everything.
		if p.Head.Ref != head || !strings.EqualFold(p.Head.Repo.FullName, r.Owner+"/"+r.Name) {
			continue
		}
		pr, err := p.checked()
		if err != nil {
			return nil, failed(executors.Validation, "GitHub named a pull request: "+err.Error())
		}
		if all = append(all, pr); len(all) == most {
			break
		}
	}
	// A full page of other branches is only a part of the list: ours may stand after it.
	if len(all) == 0 && len(found) == 100 {
		return nil, failed(executors.Network, "GitHub's list of pull requests is not whole")
	}
	return all, nil
}

// Open opens a pull request.
func (f *Forge) Open(ctx context.Context, r forge.Repository, account string, p forge.NewPullRequest) (forge.PullRequest, error) {
	var none forge.PullRequest
	res, err := f.ask(ctx, r, account, http.MethodPost, "/pulls", map[string]string{"title": p.Title, "body": p.Body, "head": p.Head, "base": p.Base})
	if err != nil {
		return none, err
	}
	if res.status != http.StatusCreated {
		return none, refused(r, account, http.MethodPost, res)
	}
	var made pull
	err = json.Unmarshal(res.content, &made)
	if err == nil {
		if pr, invalid := made.checked(); invalid == nil {
			return pr, nil
		}
	}
	// It was made; which one it is, nobody has read.
	return none, failed(executors.Unknown, "GitHub opened a pull request and its answer cannot be read", forge.ErrUnknown)
}
