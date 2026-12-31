// Package gitlab implements forge.Forge for gitlab.com and a GitLab of one's own.
//
// Reel asks GitLab itself. The token is the one glab holds for the server of origin, read through a
// pipe each time one is needed, and it goes to https on that server and nowhere else: never into an
// argument, an environment, a file or an error. glab holds one login for a server, so every call asks
// the server whose the token is, and acts only as the account it was given.
package gitlab

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Kind marks the repositories this adapter read.
const Kind = "gitlab"

const (
	// gitlab.com takes ssh on port 443 at another name, for networks that close port 22.
	public      = "gitlab.com"
	publicSSH   = "altssh.gitlab.com"
	signInWith  = "glab auth login --hostname "
	browserNote = " is signed in to glab through the browser, a login that expires and is renewed by whoever uses it: sign in with a personal token: " + signInWith
	// sshLimit bounds one question to ssh about an alias, glabLimit one call of glab.
	sshLimit  = 5 * time.Second
	glabLimit = 30 * time.Second
)

var (
	// A login, a host or a part of a path that passes may stand in a shell command and in a path of
	// the API. A host may name a port.
	plainLogin = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	plainHost  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(:[0-9]{1,5})?$`)
	plainName  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

// Forge implements forge.Forge. Its zero value asks the server of origin with the glab of PATH.
type Forge struct {
	// BaseURL is where the server is, https://<host> when empty. Plain http is taken for this machine
	// only.
	BaseURL string
	// Glab is the glab program, "glab" when empty.
	Glab string
	// SSH is the ssh program, asked which host an alias of the person's stands for, "ssh" when empty.
	SSH string
	// limit is glabLimit and sshLimit but in a test.
	limit time.Duration
	// looking is lookLimit but in a test.
	looking time.Duration
}

var _ forge.Forge = (*Forge)(nil)

// errSilent is a glab that did not answer in time, which the next call may well not meet.
var errSilent = errors.New("glab did not answer")

// failure is an error that knows why an attempt that met it failed.
type failure struct {
	kind    executors.ErrorKind
	message string
	causes  []error
}

func (f *failure) Error() string   { return "gitlab: " + f.message }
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

// Words are GitLab's own.
func (*Forge) Words(r forge.Repository) forge.Words {
	return forge.Words{Service: "GitLab", Request: "merge request", SignIn: signInWith + r.Host}
}

// named is a host that is GitLab's by its name.
func named(host string) bool {
	host, _, _ = strings.Cut(host, ":")
	return host == public || host == publicSSH || strings.HasPrefix(host, "gitlab.")
}

// Parse reads the https and ssh addresses of a GitLab: a host that is GitLab's by its name, one glab
// is signed in to, or an alias of the person's ssh that stands for one of them. Groups may be nested.
// Any name and password in the address are dropped. Of an https or ssh address it does not claim,
// it returns the host alone, so that a refusal can name it.
func (f *Forge) Parse(ctx context.Context, remote string) (forge.Repository, bool, error) {
	var none forge.Repository
	// name is the host as the address has it, ssh whether an alias may stand there, user who ssh is.
	var name, path, user string
	var ssh bool
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return none, false, nil
		}
		switch u.Scheme {
		case "https":
			name = u.Host
		case "ssh":
			// The port of ssh says nothing of where the API is.
			if _, password := u.User.Password(); password {
				return none, false, nil
			}
			name, user, ssh = u.Hostname(), u.User.Username(), true
		default:
			return none, false, nil
		}
		path = u.Path
	} else {
		// The form of scp, [user@]host:path, which a path of this disk is not.
		at, rest, ok := strings.Cut(remote, ":")
		if !ok || strings.Contains(at, "/") {
			return none, false, nil
		}
		if i := strings.LastIndex(at, "@"); i >= 0 {
			user, at = at[:i], at[i+1:]
		}
		name, path, ssh = at, rest, true
	}
	name = strings.ToLower(name)
	if plainHost.MatchString(name) {
		none.Host = name
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	r := forge.Repository{Host: name, Owner: strings.Join(parts[:len(parts)-1], "/"), Name: parts[len(parts)-1], Kind: Kind}
	// Asked first: no program is started for what would be no repository.
	if !valid(r) || ssh && named(name) && !strings.EqualFold(user, "git") {
		return none, false, nil
	}
	ours, err := f.ours(ctx, name)
	if err == nil && !ours && ssh {
		// What ssh says goes to glab, so it has to pass as a host of an address does.
		if r.Host, err = f.standsFor(ctx, name); err == nil && plainHost.MatchString(r.Host) {
			ours, err = f.ours(ctx, r.Host)
		}
	}
	if err != nil || !ours {
		return none, false, err
	}
	if r.Host == publicSSH {
		r.Host = public
	}
	return r, true, nil
}

// ours reports whether the host is a GitLab: by its name, or because glab is signed in to it.
func (f *Forge) ours(ctx context.Context, host string) (bool, error) {
	if named(host) {
		return true, nil
	}
	login, err := f.setting(ctx, host, "user")
	switch {
	case errors.Is(err, errSilent) || ctx.Err() != nil:
		return false, failed(executors.Network, "whether "+host+" is a GitLab could not be told: glab did not answer", errSilent)
	case err != nil:
		// No glab, or one that does not know the question.
		return false, nil
	}
	return login != "", nil
}

// standsFor asks ssh which host it would reach by the name, "" when it does not say.
func (f *Forge) standsFor(ctx context.Context, alias string) (string, error) {
	if !plainHost.MatchString(alias) {
		return "", nil
	}
	asking, cancel := context.WithTimeout(ctx, cmp.Or(f.limit, sshLimit))
	defer cancel()
	cmd := exec.CommandContext(asking, cmp.Or(f.SSH, "ssh"), "-G", alias)
	cmd.Env, cmd.WaitDelay = own("HOME", "PATH", "USER", "LANG"), time.Second
	out, err := cmd.Output()
	switch {
	case asking.Err() != nil:
		return "", failed(executors.Network, "what "+alias+" stands for could not be told: ssh did not answer", asking.Err())
	case err != nil:
		return "", nil
	}
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "hostname "); ok && !strings.EqualFold(name, alias) {
			return strings.ToLower(name), nil
		}
	}
	return "", nil
}

func valid(r forge.Repository) bool {
	if !plainHost.MatchString(r.Host) || r.Owner == "" {
		return false
	}
	return !slices.ContainsFunc(strings.Split(r.Owner+"/"+r.Name, "/"), func(part string) bool {
		return !plainName.MatchString(part)
	})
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

// environment is what glab needs to find the person's login. Above all it holds no token and no
// GITLAB_ or CI variable: one would be used in place of the login, or point glab elsewhere.
func environment() []string {
	return append(own("HOME", "PATH", "USER", "LANG", "GLAB_CONFIG_DIR", "XDG_CONFIG_HOME",
		"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"),
		"GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false")
}

func (f *Forge) program() string {
	name := cmp.Or(f.Glab, "glab")
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}

// glab runs glab and returns its output, which is the caller's to clear. It starts at the root: in a
// repository it would take the settings of that one, another login among them. What it says on a
// failure goes into no error.
func (f *Forge) glab(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	asking, cancel := context.WithTimeout(ctx, cmp.Or(f.limit, glabLimit))
	defer cancel()
	cmd := exec.CommandContext(asking, f.program(), args...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = environment(), "/", time.Second
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case asking.Err() != nil:
		return nil, errSilent
	}
	return out, err
}

// setting is what glab keeps for a host, "" when it keeps nothing. It reads no network.
func (f *Forge) setting(ctx context.Context, host, key string) (string, error) {
	out, err := f.glab(ctx, "", "config", "get", key, "--host", host)
	return strings.TrimSpace(string(out)), err
}

// unread is what a failure to hear from glab means where the server is already known.
func unread(ctx context.Context, err error, otherwise string) error {
	switch {
	case ctx.Err() != nil:
		return failed(executors.Cancelled, "asking glab was cancelled", ctx.Err())
	case errors.Is(err, errSilent):
		return failed(executors.Network, err.Error(), err)
	}
	return noAccount(otherwise)
}

// Accounts is the login glab holds for the server, which is one or none.
func (f *Forge) Accounts(ctx context.Context, r forge.Repository) ([]string, error) {
	if !plainHost.MatchString(r.Host) {
		return nil, noAccount("this is no server's name")
	}
	login, err := f.setting(ctx, r.Host, "user")
	if err != nil {
		return nil, unread(ctx, err, "glab does not say who is signed in to "+r.Host+"; sign in with: "+signInWith+r.Host)
	}
	if !plainLogin.MatchString(login) {
		return nil, nil
	}
	return []string{login}, nil
}

// token is the one glab holds for the server, for the caller to clear.
func (f *Forge) token(ctx context.Context, host, account string) ([]byte, error) {
	none := "glab gives no token for " + account + " on " + host + "; sign in with: " + signInWith + host
	oauth, err := f.setting(ctx, host, "is_oauth2")
	switch {
	case err != nil:
		return nil, unread(ctx, err, none)
	case oauth == "true":
		return nil, noAccount(account + browserNote + host)
	}
	out, err := f.glab(ctx, "protocol=https\nhost="+host+"\n\n", "auth", "git-credential", "get")
	defer clear(out)
	if err != nil {
		return nil, unread(ctx, err, none)
	}
	for line := range bytes.Lines(out) {
		if value, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r\n"), []byte("password=")); ok && len(value) > 0 && !bytes.ContainsAny(value, " \r\n") {
			return bytes.Clone(value), nil
		}
	}
	return nil, noAccount(none)
}

// BoardToken is the token glab holds for the server at the address, for the caller to clear. No account is the one login
// glab has there. The server is not asked whose the token is: who takes it asks that before anything else.
func (f *Forge) BoardToken(ctx context.Context, address, account string) ([]byte, error) {
	host, ok := strings.CutPrefix(address, "https://")
	if !ok || !plainHost.MatchString(host) {
		return nil, failed(executors.Configuration, "the address of the board is no server of GitLab")
	}
	if account == "" {
		logins, err := f.Accounts(ctx, forge.Repository{Host: host})
		switch {
		case err != nil:
			return nil, err
		case len(logins) == 0:
			return nil, noAccount("glab is signed in to " + host + " as nobody; sign in with: " + signInWith + host)
		}
		account = logins[0]
	}
	if !plainLogin.MatchString(account) {
		return nil, noAccount("the account is not a login of GitLab")
	}
	return f.token(ctx, host, account)
}

// base is where the server of the repository is.
func (f *Forge) base(r forge.Repository) (string, error) {
	base := strings.TrimSuffix(cmp.Or(f.BaseURL, "https://"+r.Host), "/")
	at, err := url.Parse(base)
	if err != nil || at.User != nil || at.Host == "" || at.Scheme != "https" && !(at.Scheme == "http" && loopback(at.Hostname())) {
		return "", failed(executors.Configuration, "the address of the server is not https")
	}
	return base, nil
}

func loopback(name string) bool {
	ip := net.ParseIP(name)
	return name == "localhost" || ip != nil && ip.IsLoopback()
}

// Owns takes an address of a merge request of the repository, in whatever case.
func (*Forge) Owns(r forge.Repository, address string) bool {
	u, err := url.Parse(address)
	prefix := "/" + r.Owner + "/" + r.Name + "/-/merge_requests/"
	return err == nil && strings.EqualFold(u.Host, r.Host) && len(u.Path) > len(prefix) && strings.EqualFold(u.Path[:len(prefix)], prefix)
}

// Number takes an address of a merge request or of a part of it.
func (f *Forge) Number(r forge.Repository, address string) (int, bool) {
	u, err := url.Parse(address)
	if err != nil || !f.Owns(r, address) {
		return 0, false
	}
	_, rest, _ := strings.Cut(u.Path, "/-/merge_requests/")
	digits, _, _ := strings.Cut(rest, "/")
	n, err := strconv.ParseUint(digits, 10, 31)
	return int(n), err == nil && n > 0
}

// Remote is the https address, and settings by which git asks glab for the token. The helpers git
// has, the person's keychain among them, are taken off first. The helper gives the token only while
// glab is signed in as the account with a personal token: the project's scripts run between the
// check of the account and the push.
func (f *Forge) Remote(r forge.Repository, account string) (string, []string) {
	base, err := f.base(r)
	if err != nil || !valid(r) {
		return "https://" + r.Host, []string{"-c", "credential.helper="}
	}
	key := "credential." + base + ".helper="
	settings := []string{"-c", key}
	// An account that is no login gets no helper: the push then fails for want of a token.
	if plainLogin.MatchString(account) {
		program := "'" + strings.ReplaceAll(f.program(), "'", `'\''`) + "'"
		config := func(name string) string {
			return `"$(` + program + ` config get ` + name + ` --host ` + r.Host + ` 2>/dev/null)"`
		}
		// The token passes from glab to git through pipes; printf is the shell's own, so it stands in
		// no process's arguments.
		helper := `!f() { test "$1" = get || return 0; cd / || return 1; ` +
			`unset GITLAB_TOKEN GITLAB_ACCESS_TOKEN OAUTH_TOKEN GITLAB_HOST GL_HOST GITLAB_API_HOST API_PROTOCOL CI CI_JOB_TOKEN GITLAB_CI GLAB_ENABLE_CI_AUTOLOGIN DEBUG GLAB_DEBUG_HTTP; ` +
			`export GLAB_CHECK_UPDATE=false GLAB_SEND_TELEMETRY=false; ` +
			`test ` + config("user") + ` = ` + account + ` || return 1; test ` + config("is_oauth2") + ` != true || return 1; ` +
			`t=$(printf 'protocol=https\nhost=` + r.Host + `\n\n' | ` + program + ` auth git-credential get 2>/dev/null | sed -n 's/^password=//p'); ` +
			`test -n "$t" || return 1; echo username=oauth2; printf 'password=%s\n' "$t"; }; f`
		settings = append(settings, "-c", key+helper)
	}
	return base + "/" + r.Owner + "/" + r.Name + ".git", settings
}
