package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

var _ forge.Forge = (*Forge)(nil)

// A token of no kind that artifacts.Redact knows: only holding it back keeps it out.
const token = "tok-LANTERN-held-in-memory-only"

var repo = forge.Repository{Host: "github.com", Owner: "owner", Name: "name", Kind: Kind}

// fakeGH writes down what it was told and answers as gh does.
func fakeGH(t *testing.T) (program string, seen func() string) {
	t.Helper()
	return ghHolding(t, `{"state":"success","login":"second","active":false},{"state":"error","login":"first","active":true},{"state":"error","login":"-bad;rm"}`)
}

// ghHolding is a gh with these accounts.
func ghHolding(t *testing.T, accounts string) (program string, seen func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	program = filepath.Join(dir, "gh it's") // a path a shell would take apart
	script := "#!/bin/sh\n" +
		"{ echo \"args: $*\"; /usr/bin/env; } >> '" + log + "'\n" +
		"case \"$2\" in\n" +
		"token) [ \"$6\" = nobody ] && { echo 'no oauth token found' >&2; exit 1; }; echo " + token + " ;;\n" +
		`status) echo '{"hosts":{"github.com":[` + accounts + `]}}' ;;` + "\n" +
		"esac\n"
	// No other test may fork meanwhile: its child would hold the file open for writing, and Linux
	// refuses to run such a file.
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return program, func() string {
		b, _ := os.ReadFile(log)
		return string(b)
	}
}

func client(t *testing.T, handler http.HandlerFunc) (*Forge, func() string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	program, seen := fakeGH(t)
	return &Forge{BaseURL: server.URL, GH: program}, seen
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func TestTheTokenStaysInMemory(t *testing.T) {
	// Not parallel: it sets variables of the process.
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(name, "persons-own-token")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()

	var authorization []string
	f, seen := client(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = append(authorization, r.Header.Get("Authorization"))
		// A server that quotes what it was sent.
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, `{"message":"bad credentials `+r.Header.Get("Authorization")+` and ghp_`+strings.Repeat("a1", 20)+`"}`)
	})
	var errs []error
	_, err := f.Check(ctx, repo, "first")
	errs = append(errs, err)
	_, _, err = f.Find(ctx, repo, "first", "reel/x")
	errs = append(errs, err)
	_, err = f.Open(ctx, repo, "first", forge.NewPullRequest{Title: "t", Head: "h", Base: "main"})
	errs = append(errs, err)
	for _, err := range errs {
		if err == nil || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "ghp_a1") {
			t.Errorf("error: %v", err)
		}
	}
	if want := []string{"Bearer " + token, "Bearer " + token, "Bearer " + token}; !slices.Equal(authorization, want) {
		t.Errorf("authorization %q", authorization)
	}

	// Git asks for the token by the settings, which hold none, and another helper of the person's is
	// neither asked nor told to keep it.
	address, settings := f.Remote(repo, "first")
	stored := filepath.Join(home, "stored")
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"),
		[]byte("[credential]\n\thelper = \"!f() { echo $1 >> '"+stored+"'; echo username=other; echo password=other; }; f\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git := func(verb, input string) string {
		t.Helper()
		c := exec.CommandContext(ctx, "git", append(slices.Clone(settings), "credential", verb)...)
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GH_TOKEN=persons-own-token"}
		c.Dir = home
		c.Stdin = strings.NewReader(input)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git credential %s: %v: %s", verb, err, out)
		}
		return string(out)
	}
	ask := "url=" + address + "\n\n"
	filled := git("fill", ask)
	if !strings.Contains(filled, "username=first\n") || !strings.Contains(filled, "password="+token+"\n") {
		t.Errorf("git was given %q", filled)
	}
	git("approve", filled+"\n")
	if _, err := os.Stat(stored); !errors.Is(err, fs.ErrNotExist) {
		t.Error("another helper was asked")
	}

	log := seen()
	if !strings.Contains(log, "args: auth token --hostname github.com --user first\n") {
		t.Errorf("gh was told:\n%s", log)
	}
	for _, not := range []string{token, "persons-own-token", "GH_TOKEN=", "GITHUB_TOKEN="} {
		if strings.Contains(log, not) {
			t.Errorf("gh saw %q", not)
		}
	}
	all := address + strings.Join(settings, " ")
	if strings.Contains(all, token) || strings.Contains(all, base64.StdEncoding.EncodeToString([]byte(token))) {
		t.Errorf("the settings hold the token: %s", all)
	}
	// Nothing was written that holds it.
	filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), token) {
			t.Errorf("%s holds the token", path)
		}
		return nil
	})
}

func TestALoginThatIsNoneReachesNothing(t *testing.T) {
	t.Parallel()
	f, seen := client(t, answer(200, `{}`))
	ctx := context.Background()
	for _, login := range []string{"", "-x", "a b", "a;rm -rf /", "$(id)", "a\nb"} {
		if _, err := f.Check(ctx, repo, login); !errors.Is(err, forge.ErrAccount) {
			t.Errorf("%q: %v", login, err)
		}
		_, settings := f.Remote(repo, login)
		if login != "" && strings.Contains(strings.Join(settings, " "), login) {
			t.Errorf("%q is in the settings %q", login, settings)
		}
	}
	for _, bad := range []forge.Repository{
		{Host: "example.com", Owner: "o", Name: "n"}, {Host: "github.com", Owner: "o/x", Name: "n"},
		{Host: "github.com", Owner: "o", Name: ".."}, {Host: "github.com", Owner: "o", Name: "n?x"},
	} {
		if _, err := f.Check(ctx, bad, "first"); err == nil {
			t.Errorf("%+v was asked for", bad)
		}
	}
	if seen() != "" {
		t.Errorf("gh was run: %s", seen())
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	// The machine's own ssh is not asked.
	f := Forge{SSH: "/nonexistent/ssh"}
	for _, address := range []string{
		"https://github.com/owner/name", "https://github.com/owner/name.git", "https://github.com/owner/name/",
		"https://user:hunter2@github.com/owner/name.git", "https://token@github.com/owner/name",
		"git@github.com:owner/name.git", "git@github.com:owner/name", "ssh://git@github.com/owner/name.git",
	} {
		if got, ok, _ := f.Parse(t.Context(), address); !ok || got != repo {
			t.Errorf("%q: %+v %v", address, got, ok)
		}
	}
	for _, address := range []string{
		"", "/srv/git/name.git", "file:///owner/name", "http://github.com/owner/name", "git://github.com/owner/name",
		"https://gitlab.com/owner/name", "https://github.com.evil.example/owner/name", "https://evil.example/github.com/owner/name",
		"https://github.com/owner", "https://github.com/owner/name/extra", "https://github.com/owner/..",
		"https://github.com:8443/owner/name", "https://github.com/owner/name?x=1", "git@github.com:owner/name/extra",
		"other@github.com:owner/name", "ssh://other@github.com/owner/name", "github.com:owner/name", "https://github.com/ow ner/name",
	} {
		if got, ok, _ := f.Parse(t.Context(), address); ok {
			t.Errorf("%q was taken for %+v", address, got)
		}
	}
}

func TestAccountsAreTheOnesGhHolds(t *testing.T) {
	t.Parallel()
	f, seen := client(t, answer(200, `{}`))
	got, err := f.Accounts(context.Background(), repo)
	if err != nil || !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("%q %v", got, err)
	}
	if strings.Contains(seen(), "show-token") || !strings.Contains(seen(), "args: auth status --hostname github.com --json hosts\n") {
		t.Errorf("gh was told %s", seen())
	}
	if _, err := f.Accounts(context.Background(), forge.Repository{Host: "example.com"}); err == nil {
		t.Error("another host was asked for")
	}
}

// AC-02: a board gets the token of the account the project works as, and none where nobody can tell which that is.
func TestABoardGetsTheTokenOfItsOwnAccount(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ holds, account, of, says string }{
		"the account of the project": {`{"login":"first"},{"login":"second"}`, "second", "second", ""},
		"the only one":               {`{"login":"first"}`, "", "first", ""},
		"one of several":             {`{"login":"first"},{"login":"second"}`, "", "", "first, second"},
		"none":                       {``, "", "", "gh auth login"},
		"one gh does not hold":       {`{"login":"first"}`, "nobody", "", "gh gives no token for nobody"},
		"an option":                  {`{"login":"first"}`, "--show", "", "not a login"},
	} {
		program, seen := ghHolding(t, c.holds)
		got, err := (&Forge{GH: program}).BoardToken(context.Background(), c.account)
		if c.of != "" && (err != nil || string(got) != token || !strings.Contains(seen(), "args: auth token --hostname github.com --user "+c.of+"\n")) {
			t.Errorf("%s: %v\n%s", name, err, seen())
		}
		if c.of == "" && (got != nil || err == nil || !strings.Contains(err.Error(), c.says) || name != "one gh does not hold" && strings.Contains(seen(), "args: auth token")) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		status  int
		body    string
		branch  string
		account bool
	}{
		"writable":    {200, `{"default_branch":"trunk","permissions":{"push":true}}`, "trunk", false},
		"read only":   {200, `{"default_branch":"trunk","permissions":{"push":false,"pull":true}}`, "", true},
		"archived":    {200, `{"default_branch":"trunk","archived":true,"permissions":{"push":true}}`, "", true},
		"not seen":    {404, `{"message":"Not Found"}`, "", true},
		"bad token":   {401, `{"message":"Bad credentials"}`, "", true},
		"forbidden":   {403, `{"message":"Resource protected"}`, "", true},
		"moved":       {301, ``, "", false},
		"broken":      {502, `oops`, "", false},
		"no branch":   {200, `{"permissions":{"push":true}}`, "", false},
		"not a reply": {200, `<html>`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var path string
			f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				answer(c.status, c.body)(w, r)
			})
			branch, err := f.Check(ctx, repo, "first")
			if branch != c.branch || (err == nil) != (c.branch != "") || errors.Is(err, forge.ErrAccount) != c.account {
				t.Errorf("%q %v", branch, err)
			}
			if path != "/repos/owner/name" {
				t.Errorf("asked %q", path)
			}
		})
	}
	// Where a text was cut differs with the number of a request in it, so that has to show (external.SameWhy).
	t.Run("a long refusal", func(t *testing.T) {
		t.Parallel()
		f, _ := client(t, answer(403, `{"message":"Request 8F2A:01 came too soon. `+strings.Repeat("wait a while ", 40)+`"}`))
		if _, err := f.Check(ctx, repo, "first"); err == nil || !strings.HasSuffix(err.Error(), "…") || len(err.Error()) > 400 {
			t.Error(err)
		}
		f, _ = client(t, answer(403, `{"message":"Resource protected"}`))
		if _, err := f.Check(ctx, repo, "first"); err == nil || strings.Contains(err.Error(), "…") {
			t.Error(err)
		}
	})
	t.Run("an account gh does not hold", func(t *testing.T) {
		t.Parallel()
		f, _ := client(t, answer(200, `{}`))
		if _, err := f.Check(ctx, repo, "nobody"); !errors.Is(err, forge.ErrAccount) {
			t.Error(err)
		}
	})
}

// A redirect would carry the token to wherever it says.
func TestNoRedirectIsFollowed(t *testing.T) {
	t.Parallel()
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	t.Cleanup(other.Close)
	f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	ctx := context.Background()
	if _, err := f.Check(ctx, repo, "first"); err == nil {
		t.Error("a redirect passed")
	}
	if _, err := f.Open(ctx, repo, "first", forge.NewPullRequest{}); err == nil || errors.Is(err, forge.ErrUnknown) {
		t.Errorf("%v", err)
	}
	if asked {
		t.Error("the redirect was followed")
	}
}

func TestOnlyALocalServerIsAskedWithoutTLS(t *testing.T) {
	t.Parallel()
	program, seen := fakeGH(t)
	f := &Forge{BaseURL: "http://api.github.example", GH: program}
	if _, err := f.Check(context.Background(), repo, "first"); err == nil {
		t.Error("a token would go over plain http")
	}
	if seen() != "" {
		t.Error("the token was fetched")
	}
}

func TestFindTakesOnlyTheBranchItAskedFor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	entry := func(number int, ref, full string) string {
		b, _ := json.Marshal(map[string]any{"number": number, "html_url": "https://github.com/owner/name/pull/7",
			"head": map[string]any{"ref": ref, "repo": map[string]any{"full_name": full}}})
		return string(b)
	}
	var query string
	f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		// A filter the server does not understand gives everything.
		io.WriteString(w, "["+entry(1, "other", "owner/name")+","+entry(2, "reel/x", "fork/name")+","+entry(7, "reel/x", "Owner/Name")+"]")
	})
	pr, found, err := f.Find(ctx, repo, "first", "reel/x")
	if err != nil || !found || pr != (forge.PullRequest{URL: "https://github.com/owner/name/pull/7", Number: 7}) {
		t.Errorf("%+v %v %v", pr, found, err)
	}
	if query != "head=owner%3Areel%2Fx&per_page=100&state=open" {
		t.Errorf("query %q", query)
	}
	if _, found, err := f.Find(ctx, repo, "first", "reel/none"); found || err != nil {
		t.Errorf("%v %v", found, err)
	}
}

func TestAllAsksForEveryPullRequestOfTheBranch(t *testing.T) {
	t.Parallel()
	entry := func(number int, ref string) string {
		b, _ := json.Marshal(map[string]any{"number": number, "html_url": "https://github.com/owner/name/pull/" + strconv.Itoa(number),
			"head": map[string]any{"ref": ref, "repo": map[string]any{"full_name": "owner/name"}}})
		return string(b)
	}
	var query string
	f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, "["+entry(9, "reel/x")+","+entry(1, "other")+","+entry(7, "reel/x")+"]")
	})
	prs, err := f.All(context.Background(), repo, "first", "reel/x")
	if err != nil || len(prs) != 2 || prs[0].Number != 9 || prs[1].Number != 7 {
		t.Errorf("%+v %v", prs, err)
	}
	if query != "head=owner%3Areel%2Fx&per_page=100&state=all" {
		t.Errorf("query %q", query)
	}
}

func TestOpenTellsARefusalFromTheUnknown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	new := forge.NewPullRequest{Title: "t", Body: "b", Head: "reel/x", Base: "main"}

	var sent map[string]any
	var method, path string
	f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		json.NewDecoder(r.Body).Decode(&sent)
		answer(201, `{"number":3,"html_url":"https://github.com/owner/name/pull/3"}`)(w, r)
	})
	pr, err := f.Open(ctx, repo, "first", new)
	if err != nil || pr.Number != 3 || method != "POST" || path != "/repos/owner/name/pulls" {
		t.Errorf("%+v %v %s %s", pr, err, method, path)
	}
	if sent["title"] != "t" || sent["body"] != "b" || sent["head"] != "reel/x" || sent["base"] != "main" {
		t.Errorf("sent %v", sent)
	}

	drop := func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			c.Close()
		}
	}
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		unknown bool
	}{
		"refused":           {answer(422, `{"message":"no"}`), false},
		"not allowed":       {answer(403, `{}`), false},
		"failed":            {answer(500, ``), true},
		"gateway":           {answer(503, ``), true},
		"lost":              {drop, true},
		"made, then broken": {answer(201, `{"num`), true},
	} {
		f, _ := client(t, c.handler)
		if _, err := f.Open(ctx, repo, "first", new); err == nil || errors.Is(err, forge.ErrUnknown) != c.unknown {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Nothing listens: the request was never sent.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	l.Close()
	program, _ := fakeGH(t)
	_, err = (&Forge{BaseURL: "http://" + address, GH: program}).Open(ctx, repo, "first", new)
	if err == nil || errors.Is(err, forge.ErrUnknown) || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("nothing listens: %v", err)
	}
}

// Several requests make one look, and one look starts gh once.
func TestALookStartsGhOnce(t *testing.T) {
	t.Parallel()
	h := newHub()
	h.runs = []object{run("build", "completed", "success", 1, 1, 1)}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	program, seen := fakeGH(t)
	if _, err := (&Forge{BaseURL: server.URL, GH: program}).State(context.Background(), repo, "first", 7, nil); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(seen(), "args: "); n != 1 {
		t.Errorf("gh was started %d times", n)
	}
}

// A gh that does not answer in time may answer the next time: that is no fault of the login or of
// the setup, which only a person could mend.
func TestAGhThatDoesNotAnswerIsTriedAgain(t *testing.T) {
	program := filepath.Join(t.TempDir(), "gh")
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	f := &Forge{GH: program, limit: 200 * time.Millisecond}
	_, listing := f.Accounts(context.Background(), repo)
	_, asking := f.Check(context.Background(), repo, "ada")
	for name, err := range map[string]error{"the accounts": listing, "a token": asking} {
		if got := executors.FailureOf(err); err == nil || got.Kind != executors.Network {
			t.Errorf("%s: %q %v", name, got.Kind, err)
		}
	}
}

func TestCheckRunsAreGitHubsAnswerAsItIs(t *testing.T) {
	t.Parallel()
	const said = `{"total_count":1,"check_runs":[{"id":7,"name":"all checks"}]}`
	var asked, authorization string
	f, seen := client(t, func(w http.ResponseWriter, r *http.Request) {
		asked, authorization = r.Method+" "+r.RequestURI, r.Header.Get("Authorization")
		io.WriteString(w, said)
	})
	got, err := f.CheckRuns(t.Context(), repo, "second", "task/x", "all checks")
	if err != nil || string(got) != said {
		t.Fatalf("%s %v", got, err)
	}
	if want := "GET /repos/owner/name/commits/task%2Fx/check-runs?check_name=all+checks&per_page=100"; asked != want {
		t.Errorf("asked %s", asked)
	}
	if authorization != "Bearer "+token || !strings.Contains(seen(), "args: auth token --hostname github.com --user second\n") {
		t.Errorf("not as the account:\n%s", seen())
	}
	if _, err := f.CheckRuns(t.Context(), repo, "nobody", "main", "checks"); !errors.Is(err, forge.ErrAccount) {
		t.Error(err)
	}
}
