package connect_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// folder asks real git. unread is why it does not say what Reel does not carry.
type folder struct{ held, unread error }

func (f *folder) Facts(ctx context.Context, root, commit string, plan *attach.Plan) (attach.Facts, error) {
	facts, err := git.FactsOf(ctx, root, commit, plan)
	return facts, errors.Join(err, f.unread)
}

func (f *folder) Free(context.Context, string) error { return f.held }

func (f *folder) Branch(ctx context.Context, root string) (attach.Branch, error) {
	return git.BranchOf(ctx, root)
}

func (f *folder) Propose(ctx context.Context, root string, with *attach.Tracker) (attach.Proposal, error) {
	return git.Propose(ctx, root, with)
}

func (f *folder) Unpushed(ctx context.Context, root, on, of string) ([]attach.Commit, error) {
	return git.Unpushed(ctx, root, on, of)
}

func (f *folder) Commit(ctx context.Context, root string, a attach.Answer) (string, error) {
	return git.CommitShown(ctx, root, a)
}

func (f *folder) Empty(ctx context.Context, root string) (bool, error) { return git.Empty(ctx, root) }

func (f *folder) Removable(ctx context.Context, root, commit string) error {
	return git.Removable(ctx, root, commit)
}

func (f *folder) Remove(ctx context.Context, root, commit string) error {
	return git.Remove(ctx, root, commit)
}

// sender stands for the leader and the forge: it asks for an account until one is given.
type sender struct {
	sentAs []string
	taken  []forge.Taken
	// connecting is whether each look at the forge asked about the sending of a connection.
	connecting []bool
}

func (s *sender) ConnectionBarred(context.Context, string) error { return nil }

func (s *sender) SendConnection(_ context.Context, _, account, _ string) (lead.ConnectionSent, error) {
	if account == "" {
		return lead.ConnectionSent{}, &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("choose")}
	}
	s.sentAs = append(s.sentAs, account)
	return lead.ConnectionSent{URL: "https://github.example/pr/1", Number: 1}, nil
}

func (s *sender) TakeBackConnection(_ context.Context, _, account string, taken forge.Taken) error {
	if account == "" {
		return &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("choose")}
	}
	s.taken = append(s.taken, taken)
	return nil
}

func (s *sender) ConnectionLimits(_ context.Context, _, account string, connecting bool) ([]attach.Limit, error) {
	s.connecting = append(s.connecting, connecting)
	if account == "" {
		return nil, errors.New("fetch https://ada:hunter2@github.example/a.git failed")
	}
	return []attach.Limit{{What: "Merging", Why: "Commits into main\u202e have to be signed.", Way: "Sign them."}, {What: "Merging by itself", Why: "No word.", Unknown: true}}, nil
}

func (s *sender) ConnectionRequest(_ context.Context, _, account string) (forge.Sent, error) {
	switch account {
	case "nobody":
		return forge.Sent{Remote: forge.HeldUnasked, Pull: forge.PullUnasked},
			&runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("choose")}
	case "none":
		return forge.Sent{Remote: forge.HeldNone, Pull: forge.PullNone, NoOrigin: true}, nil
	}
	return forge.Sent{Remote: forge.HeldOurs, Pull: forge.PullUnknown}, errors.New("fetch https://ada:hunter2@github.example/a.git failed")
}

type env struct {
	*reeltest.Env
	folder *folder
	sender *sender
	boards *boards
}

// boards are the trackers of this Reel. A section with no field is one that cannot be made.
type boards struct {
	settings.Boards
	none error
	// at are the folders a section was chosen for, each with its tracker.
	at []lead.BoardAt
}

func (b *boards) KeepsTrackers() error { return b.none }

func (b *boards) BoardEffect(what external.Setup) string { return "closes by " + what.Digest }

func (b *boards) ChosenTracker(_ context.Context, at lead.BoardAt, d external.SectionDraft, short string) (attach.Tracker, error) {
	b.at = append(b.at, at)
	if d.Field == "" {
		return attach.Tracker{}, fmt.Errorf("%w: no field is chosen", nodes.ErrRefused)
	}
	out := external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: d.Address, Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/api/users/me?fields=login"}, Name: "login"}},
		Columns: d.Columns, Policy: d.Policy, Moves: d.Moves,
	}
	out.Read.Get, out.Read.Column = "/api/issues/{issue}?fields=state", d.Field
	out.Move.Post, out.Move.Body = "/api/issues/{issue}", map[string]any{"state": "{column}"}
	return attach.Tracker{Board: out, Numbers: external.Numbers{Example: short + "-1", Pattern: regexp.QuoteMeta(short) + "-[0-9]+"}}, nil
}

func serve(t *testing.T, without bool) env {
	t.Helper()
	e := env{Env: reeltest.Empty(t), folder: &folder{}, sender: &sender{}, boards: &boards{}}
	d := e.Deps()
	d.NoRuns = "no runs here"
	d.Boards = e.boards
	d.Acts = acts.New(e.Engine, nil, "no runs here")
	if !without {
		d.Acts.Folder, d.Acts.Sender = e.folder, e.sender
	}
	e.Serve(d)
	return e
}

type answer struct {
	Remote, Pull                              string
	NoOrigin                                  bool
	State, Error, Path, Project, Service, URL string
	Moved, Add, Noted, NoRepository           bool
	Accounts                                  []string
	Branch                                    *struct{ Bare, Board bool }
	Place                                     *struct{ State, Name, Short string }
	Plan                                      *struct {
		Base, Digest, Branch string
		Bare                 bool
		Questions            []struct{ ID, Path, Was, Now string }
		Added                []struct{ Path, Content string }
		Changed              []struct{ Path, Was, Now string }
		Profiles             []struct{ Name, Because string }
		Kept, Blank, Comes   []string
		NoBoard              string
		Described            bool
		Board                *struct {
			Old, New string
			Created  bool
			Board    struct {
				Digest, Effect string
				Columns        []string
			}
		}
	}
	Reading *struct {
		Read, Files int
		Unsure      []string
		Documents   []struct{ Path, Text, Digest string }
	}
	Rows []struct {
		Path, Name, State string
		Reading           bool
	}
	Limits []struct {
		What, Why, Way string
		Unknown        bool
	}
}

// limited are the things that are said not to work, one that is not known with a question mark.
func (a answer) limited() (out []string) {
	for _, l := range a.Limits {
		out = append(out, l.What+map[bool]string{true: "?"}[l.Unknown])
	}
	return out
}

func (e env) read(page reeltest.Page) (out answer) {
	e.Helper()
	if err := json.Unmarshal([]byte(page.HTML), &out); err != nil {
		e.Fatalf("%d: %v\n%.300s", page.Status, err, page.HTML)
	}
	return out
}

// trust is the person's yes to a repository; what is none has no question.
func (e env) trust(root string) {
	e.Helper()
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		e.Must(e.Engine.SetTrust(e.Ctx, "", root, true))
	}
}

func (e env) look(root string) answer {
	e.Helper()
	e.trust(root)
	return e.read(e.Get("/connect/look?path=" + url.QueryEscape(root)))
}

func (e env) post(path string, body map[string]any) answer {
	e.Helper()
	raw, err := json.Marshal(body)
	e.Must(err)
	return e.read(e.Post("/connect", path, string(raw)))
}

func (e env) connect(root string, seen answer, yes ...string) answer {
	e.Helper()
	if seen.Plan == nil {
		e.Fatalf("no plan: %+v", seen)
	}
	return e.post("/connect", map[string]any{"path": root, "base": seen.Plan.Base, "digest": seen.Plan.Digest, "yes": yes})
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repository is one commit of the files.
func repository(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		at := filepath.Join(root, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "config", "user.name", "Ada")
	gitIn(t, root, "config", "user.email", "ada@example.invalid")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "first")
	return root
}

// jigs is a repository with Jig in it; script is what stands in the one file Jig installed.
func jigs(t *testing.T, script string) string {
	t.Helper()
	return repository(t, map[string]string{
		".ai/scripts/jig": script,
		".ai/manifest": fmt.Sprintf("jig.version: 1.5.0\njig.mode: copy\nadapters: [claude]\n---\n%s .ai/scripts/jig\n",
			jigformat.BlobHash("", []byte(installed))),
	})
}

const installed = "#!/bin/sh\n"

func branches(t *testing.T, root string) string {
	t.Helper()
	return gitIn(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/reel")
}

func TestAnEditedFileGoesOnlyWithItsOwnYes(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, "#!/bin/sh\necho mine\n")
	seen := e.look(root)
	if seen.State != "plan" || seen.Plan == nil || len(seen.Plan.Questions) != 1 {
		t.Fatalf("%+v", seen)
	}
	q := seen.Plan.Questions[0]
	if q.Path != ".ai/scripts/jig" || !strings.Contains(q.Now, "echo mine") {
		t.Errorf("%+v", q)
	}
	for _, yes := range [][]string{{}, {"another file"}} {
		if got := e.connect(root, seen, yes...); got.Error == "" || branches(t, root) != "" {
			t.Errorf("%v: %+v %q", yes, got, branches(t, root))
		}
	}
	got := e.connect(root, seen, q.ID)
	if got.State != "waits" || got.Error != "" || !got.Noted || branches(t, root) != "refs/heads/reel/attach" {
		t.Errorf("%+v %q", got, branches(t, root))
	}
}

// A yes is for what was shown, so a file that is no plain text is shown too, with nothing in it hidden.
func TestAnEditThatIsNoPlainTextIsShown(t *testing.T) {
	e := serve(t, false)
	seen := e.look(jigs(t, "#!/bin/sh\necho caf\xe9\x00 \u202e\n"))
	if seen.Plan == nil || len(seen.Plan.Questions) != 1 {
		t.Fatalf("%+v", seen)
	}
	if now := seen.Plan.Questions[0].Now; now != "#!/bin/sh\necho caf\\xe9\\x00 \\u202e\n" {
		t.Errorf("%q", now)
	}
}

func TestAFolderThatCanBeAddedTodayStillCanBe(t *testing.T) {
	added := func(e env, root, state string) {
		t.Helper()
		if got := e.look(root); got.State != state || !got.Add {
			t.Errorf("%s: %+v", state, got)
		}
		body := `{"path":` + strconv.Quote(root) + `}`
		if page := e.Post("/connect", "/projects", body); page.Component != "Settings" {
			t.Errorf("%s: not added: %s %d", state, page.Component, page.Status)
		}
		if got := e.look(root); got.Add || got.Project == "" {
			t.Errorf("%s, listed: %+v", state, got)
		}
	}
	e := serve(t, false)
	added(e, repository(t, map[string]string{"a": "b"}), "plan")
	foreign := jigs(t, installed)
	gitIn(t, foreign, "branch", "reel/attach")
	added(e, foreign, "foreign")
	e.folder.held = errors.New("git is held off the project")
	added(e, jigs(t, installed), "refused")
	added(serve(t, true), jigs(t, installed), "refused")

	other := serve(t, false)
	other.Engine.MayAdd = func(context.Context, string) error { return nodes.Elsewhere("a project of stable") }
	if got := other.look(jigs(t, installed)); got.State != "refused" || got.Add {
		t.Errorf("the other line's: %+v", got)
	}
}

func TestTheFirstConnectionIsOnAPageWhileThereIsNoProject(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, installed)
	at := "/connect?path=" + url.QueryEscape(root)
	if page := e.Get(at); page.Component != "Connect" || string(page.Props["path"]) != strconv.Quote(root) {
		t.Errorf("%s %s", page.Component, page.Props["path"])
	}
	e.connect(root, e.look(root))
	if page := e.Get("/"); page.Component != "Empty" {
		t.Errorf("a project before the merge: %s", page.Component)
	}
	rows := e.read(e.Get("/connect/rows")).Rows
	if len(rows) != 1 || rows[0].Path != root || rows[0].State != "waits" || rows[0].Name != filepath.Base(root) {
		t.Fatalf("%+v", rows)
	}
	if got := e.post("/connect/forget", map[string]any{"path": root}); got.Error != "" {
		t.Errorf("%+v", got)
	}
	if rows := e.read(e.Get("/connect/rows")).Rows; len(rows) != 0 || branches(t, root) == "" {
		t.Errorf("%+v %q", rows, branches(t, root))
	}
}

func TestAMovedPlanIsShownAnewAndCommitsNothing(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, "#!/bin/sh\necho mine\n")
	seen := e.look(root)
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "main moved")
	got := e.connect(root, seen, seen.Plan.Questions[0].ID)
	if !got.Moved || got.Plan == nil || got.Plan.Base == seen.Plan.Base || branches(t, root) != "" {
		t.Errorf("%+v %q", got, branches(t, root))
	}
}

func TestAnAccountIsChosenAndNoPasswordIsShown(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, installed)
	got := e.post("/connect/send", map[string]any{"path": root})
	if fmt.Sprint(got.Accounts) != "[ada bob]" || got.Service != "GitHub" || got.URL != "" {
		t.Errorf("%+v", got)
	}
	got = e.post("/connect/send", map[string]any{"path": root, "account": "bob"})
	if got.URL == "" || fmt.Sprint(e.sender.sentAs) != "[bob]" {
		t.Errorf("%+v %v", got, e.sender.sentAs)
	}
	said := e.read(e.Get("/connect/request?path=" + url.QueryEscape(root))).Error
	if said == "" || strings.Contains(said, "hunter2") {
		t.Errorf("%q", said)
	}
}

func TestOnlyAFolderInNoRepositoryIsOfferedOne(t *testing.T) {
	e := serve(t, false)
	if got := e.look(t.TempDir()); got.State != "refused" || !got.NoRepository || got.Add {
		t.Errorf("a plain folder: %+v", got)
	}
	inside := filepath.Join(repository(t, map[string]string{"sub/a": "b"}), "sub")
	for _, path := range []string{inside, filepath.Join(t.TempDir(), "gone")} {
		if got := e.look(path); got.State != "refused" || got.NoRepository {
			t.Errorf("%s: %+v", path, got)
		}
	}
}

// A yes is asked for every file of the commit, so the page is given each of them whole.
func TestAFolderWithoutJigIsShownWhole(t *testing.T) {
	e := serve(t, false)
	root := repository(t, map[string]string{"package.json": "{}\n", "AGENTS.md": "# Ours \u202e\n", ".ai/knowledge/RULES.md": "# Ours\n"})
	seen := e.look(root)
	if seen.State != "plan" || seen.Plan == nil || !seen.Plan.Bare || len(seen.Plan.Questions) != 0 {
		t.Fatalf("%+v", seen)
	}
	if fmt.Sprint(seen.Plan.Profiles) != "[{generic } {node package.json}]" || fmt.Sprint(seen.Plan.Kept) != "[.ai/knowledge/RULES.md]" {
		t.Errorf("%v %v", seen.Plan.Profiles, seen.Plan.Kept)
	}
	got := e.connect(root, seen)
	if got.State != "waits" || got.Error != "" {
		t.Fatalf("%+v", got)
	}
	// Looked at anew, the waiting branch still says which steps it had.
	if at := e.look(root); at.Branch == nil || !at.Branch.Bare {
		t.Errorf("%+v", at.Branch)
	}
	shown := map[string]string{}
	for _, f := range seen.Plan.Added {
		shown[f.Path] = f.Content
	}
	for _, f := range seen.Plan.Changed {
		shown[f.Path] = f.Now
		if f.Path == "AGENTS.md" && f.Was != "# Ours \\u202e\n" {
			t.Errorf("was: %q", f.Was)
		}
	}
	made := strings.Fields(gitIn(t, root, "diff", "--no-renames", "--name-only", "main", "reel/attach"))
	if len(made) != len(shown) || shown[".ai/knowledge/GLOSSARY.md"] == "" {
		t.Errorf("shown %d, made %v", len(shown), made)
	}
	for _, path := range made {
		// git() takes the line break of the end off, here as in the file that was shown.
		want := strings.TrimSpace(shown[path])
		if at := gitIn(t, root, "show", "reel/attach:"+path); path != "AGENTS.md" && at != want {
			t.Errorf("%s: %q, shown %q", path, at, want)
		}
	}
}

// The page is given each proposed document word for word, and its yes goes by the digest of that text.
func TestTheProposedDocumentsAreShownAndDecidedOnByTheirDigest(t *testing.T) {
	e := serve(t, false)
	root := repository(t, map[string]string{"a": "b"})
	text := "# Glossary\n\nTab\there, <b>é</b> \U0001F600.\n"
	content, err := json.Marshal(attach.Reading{Commit: "c", Files: 9, Read: 4, Unsure: []string{"who calls it"}, Documents: map[string]string{attach.Glossary: text}})
	e.Must(err)
	e.Must(e.Engine.KeepReading(t.Context(), root, "", content))
	seen := e.look(root)
	if seen.Reading == nil || seen.Reading.Read != 4 || seen.Reading.Files != 9 || len(seen.Reading.Documents) != 1 {
		t.Fatalf("%+v", seen)
	}
	d := seen.Reading.Documents[0]
	if d.Path != attach.Glossary || d.Text != text || d.Digest != attach.TextDigest(text) {
		t.Errorf("%+v", d)
	}
	press := func(digest string) answer {
		return e.post("/connect", map[string]any{"path": root, "base": seen.Plan.Base, "digest": seen.Plan.Digest,
			"decisions": []map[string]any{{"path": d.Path, "digest": digest, "accept": true}}})
	}
	if got := press("0"); !got.Moved || got.Reading == nil || branches(t, root) != "" {
		t.Errorf("another text: %+v", got)
	}
	if got := press(d.Digest); got.State != "waits" || got.Error != "" {
		t.Fatalf("%+v", got)
	}
	if at := gitIn(t, root, "show", "reel/attach:"+attach.Glossary); at != strings.TrimSpace(text) {
		t.Errorf("%q", at)
	}
}

// The page is told what an agent could write, why none can be started, and which of the folders
// being connected has documents that wait.
func TestThePageIsToldWhatAnAgentCanDo(t *testing.T) {
	e := serve(t, false)
	root := repository(t, map[string]string{".ai/knowledge/RULES.md": "# Ours\n"})
	if page := e.Get("/connect"); string(page.Props["startable"]) != `"no runs here"` {
		t.Errorf("%s", page.Props["startable"])
	}
	if seen := e.look(root); fmt.Sprint(seen.Plan.Blank) != fmt.Sprint([]string{attach.Glossary, attach.Architecture}) {
		t.Errorf("%v", seen.Plan.Blank)
	}
	e.Must(e.Engine.KeepConnection(t.Context(), root, ""))
	if rows := e.read(e.Get("/connect/rows")).Rows; len(rows) != 1 || rows[0].Reading {
		t.Errorf("%+v", rows)
	}
	e.Must(e.Engine.KeepReading(t.Context(), root, "", []byte(`{}`)))
	if rows := e.read(e.Get("/connect/rows")).Rows; len(rows) != 1 || !rows[0].Reading {
		t.Errorf("%+v", rows)
	}
}

func TestAConnectionIsTakenBackFromThePage(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, "#!/bin/sh\n")
	waits := e.connect(root, e.look(root))
	if waits.State != "waits" {
		t.Fatalf("%+v", waits)
	}
	at := func(account string) answer {
		t.Helper()
		return e.read(e.Get("/connect/request?account=" + account + "&path=" + url.QueryEscape(root)))
	}
	if got := at("nobody"); got.Service != "GitHub" || len(got.Accounts) != 2 || got.Remote != "unasked" || got.Error != "" {
		t.Errorf("accounts to choose from: %+v", got)
	}
	if got := at("none"); !got.NoOrigin || got.Remote != "none" {
		t.Errorf("no origin: %+v", got)
	}
	if got := at("ada"); got.Remote != "ours" || got.Pull != "unknown" || got.Error == "" || strings.Contains(got.Error, "hunter2") {
		t.Errorf("what is known and why not all: %+v", got)
	}
	commit := gitIn(t, root, "rev-parse", "reel/attach")
	body := map[string]any{"path": root, "commit": commit, "sent": true, "pull": "https://github.example/pr/1"}
	if got := e.post("/connect/take-back", body); len(got.Accounts) != 2 || got.Error != "" || branches(t, root) == "" {
		t.Errorf("an account first: %+v", got)
	}
	body["account"] = "bob"
	if got := e.post("/connect/take-back", body); got.Error != "" || len(got.Accounts) != 0 || branches(t, root) != "" {
		t.Errorf("taken back: %+v %q", got, branches(t, root))
	}
	want := forge.Taken{Commit: commit, Sent: true, Pull: "https://github.example/pr/1"}
	if len(e.sender.taken) != 1 || e.sender.taken[0] != want {
		t.Errorf("%+v", e.sender.taken)
	}
	if got := e.post("/connect/take-back", map[string]any{"path": root, "commit": "abc"}); got.Error == "" {
		t.Errorf("a refusal is said: %+v", got)
	}
}

func TestAFolderWithNoCommitIsNotOffered(t *testing.T) {
	e := serve(t, false)
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "main")
	got := e.look(root)
	if got.State != "refused" || got.Add || !strings.Contains(got.Error, "has no commit yet. Make the first one with `git commit`") {
		t.Errorf("%+v", got)
	}
}

// AC-02, AC-11: the plan with a chosen board shows the file of the process and the board as it is read back, and "Connect"
// takes it in that same form. What stands in the way is said, and the plan is then the one without it.
func TestABoardIsShownAndConnectedAsItWasChosen(t *testing.T) {
	e := serve(t, false)
	root := repository(t, map[string]string{"a": "b", ".reel/process.yaml": "schema: 1\n"})
	tracker := map[string]any{"kind": "youtrack", "address": "https://team.youtrack.cloud", "field": "state", "columns": []string{"Open", "<b>Done</b>"}, "policy": "forward",
		"moves": []map[string]any{{"event": "merged", "column": "<b>Done</b>"}}, "short": "BOOK"}
	plain := e.look(root)
	if plain.Plan == nil || plain.Plan.Board != nil || plain.Plan.NoBoard != "" || plain.Plan.Described || plain.Place != nil {
		t.Fatalf("%+v", plain)
	}
	e.Must(e.Engine.AskPlace(t.Context(), root, nodes.TrackerPlace{Kind: "youtrack", Address: "https://team.youtrack.cloud", Name: "Bookshelf", Short: "BOOK", By: "1-7"}))
	seen := e.post("/connect/look", map[string]any{"path": root, "tracker": tracker})
	if seen.Plan == nil || seen.Plan.Board == nil || seen.Place == nil || seen.Place.State != "asked" || seen.Place.Short != "BOOK" {
		t.Fatalf("%+v", seen)
	}
	board := seen.Plan.Board
	if board.Old != "schema: 1\n" || !strings.HasPrefix(board.New, board.Old) || board.Created || board.Board.Digest == "" || board.Board.Effect != "closes by "+board.Board.Digest || fmt.Sprint(board.Board.Columns) != "[Open <b>Done</b>]" {
		t.Errorf("%+v", board)
	}
	for _, f := range seen.Plan.Changed {
		if f.Path == ".reel/process.yaml" {
			t.Errorf("the file of the board is shown twice: %+v", f)
		}
	}
	press := func(with any, digest string) answer {
		return e.post("/connect", map[string]any{"path": root, "account": "bob", "base": seen.Plan.Base, "digest": digest, "tracker": with})
	}
	// Another choice than the one shown commits nothing, and is shown.
	other := maps.Clone(tracker)
	other["columns"] = []string{"Todo", "<b>Done</b>"}
	if got := press(other, seen.Plan.Digest); !got.Moved || got.Plan == nil || got.Plan.Board == nil || got.Plan.Board.Board.Columns[0] != "Todo" || branches(t, root) != "" {
		t.Errorf("another choice: %+v", got)
	}
	unmade := map[string]any{"short": "BOOK"}
	if got := e.post("/connect/look", map[string]any{"path": root, "tracker": unmade}); got.Plan == nil || got.Plan.Board != nil || got.Plan.NoBoard != "No field is chosen." || got.Plan.Digest != plain.Plan.Digest {
		t.Errorf("no section: %+v", got)
	}
	if got := press(unmade, plain.Plan.Digest); got.Error != "No field is chosen." || branches(t, root) != "" {
		t.Errorf("connected with no section: %+v", got)
	}
	if got := press(tracker, seen.Plan.Digest); got.State != "waits" || got.Error != "" || got.Branch.Board || got.Place == nil {
		t.Fatalf("%+v", got)
	}
	if asked := e.boards.at; len(asked) < 2 || asked[0] != (lead.BoardAt{Folder: root, Kind: "youtrack"}) || !slices.Contains(asked, lead.BoardAt{Folder: root, Kind: "youtrack", Account: "bob"}) {
		t.Errorf("a section is chosen for %+v", asked)
	}
	if at := gitIn(t, root, "show", "reel/attach:.reel/process.yaml"); at+"\n" != board.New {
		t.Errorf("%q, shown %q", at, board.New)
	}
	gitIn(t, root, "merge", "-q", "--ff-only", "reel/attach")
	if got := e.look(root); got.State != "connected" || !got.Branch.Board {
		t.Errorf("merged: %+v", got)
	}
}

// AC-03: the first look says that the folder has a board of its own, so that none is offered.
func TestAFolderWithABoardIsSaidToHaveOne(t *testing.T) {
	e := serve(t, false)
	for name, section := range map[string]string{"a board": "board:\n  policy: forward\n", "one that cannot be read": "board: {}\n"} {
		root := repository(t, map[string]string{"a": "b", ".reel/process.yaml": "schema: 1\n" + section})
		if got := e.look(root); got.Plan == nil || !got.Plan.Described || got.Plan.NoBoard != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// AC-11: a Reel that keeps no tokens has no such block.
func TestThePageHasABlockForATrackerWhereOneCanBeSetUp(t *testing.T) {
	e := serve(t, false)
	offered := func() string { return string(e.Get("/connect").Props["tracker"]) }
	if offered() != "true" {
		t.Errorf("%s", offered())
	}
	d := e.Deps()
	d.Boards = &boards{none: errors.New("no tokens are kept here")}
	e.Serve(d)
	if offered() != "false" {
		t.Errorf("no tokens: %s", offered())
	}
	e.Serve(e.Deps())
	if offered() != "false" {
		t.Errorf("no runs: %s", offered())
	}
}

// What will not work is said beside every state in which the folder can be taken up, and never in place of it. It is of
// the commit the state is about: the waiting branch with the profiles of its plan, else the default branch.
func TestWhatWillNotWorkIsSaidBesideEveryState(t *testing.T) {
	e := serve(t, false)
	parts := func(root string) string {
		gitIn(t, root, "update-index", "--add", "--cacheinfo", "160000,"+gitIn(t, root, "rev-parse", "HEAD")+",lib\u202e")
		gitIn(t, root, "commit", "-qm", "a module")
		return root
	}
	says := func(root, state string, want ...string) answer {
		t.Helper()
		got := e.look(root)
		if got.State != state || !slices.Equal(got.limited(), want) {
			t.Errorf("%s, not %s: %v, not %v", got.State, state, got.limited(), want)
		}
		return got
	}
	root := parts(repository(t, map[string]string{"go.mod": "module a\n", "a.go": "package a\n"}))
	seen := says(root, "plan", "Submodules")
	if why := seen.Limits[0].Why; !strings.Contains(why, `"lib\u202e"`) {
		t.Errorf("the name is shown as %q", why)
	}
	// The answer to the plan is the same with what is said beside it.
	if got := e.connect(root, seen); got.State != "waits" || !slices.Equal(got.limited(), []string{"Submodules"}) {
		t.Errorf("%+v", got)
	}
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "more")
	says(root, "behind", "Submodules")
	gitIn(t, root, "merge", "-q", "--no-edit", "reel/attach")
	says(root, "connected", "Submodules")
	// Taken back, the project names no checks again; merged on the server alone, it will have them after the pull.
	merged := gitIn(t, root, "rev-parse", "HEAD")
	gitIn(t, root, "revert", "-m", "1", "--no-edit", "HEAD")
	says(root, "old", "Submodules", "Merging by itself")
	gitIn(t, root, "update-ref", "refs/remotes/origin/main", merged)
	gitIn(t, root, "reset", "-q", "--hard", merged+"^1")
	says(root, "pull", "Submodules")

	foreign := parts(jigs(t, installed))
	says(foreign, "plan", "Submodules", "Merging by itself")
	gitIn(t, foreign, "branch", "reel/attach")
	says(foreign, "foreign", "Submodules", "Merging by itself")

	// A plan that cannot be made leaves the folder one that can be added.
	aside := parts(jigs(t, installed))
	gitIn(t, aside, "switch", "-qc", "task/one")
	if got := says(aside, "refused", "Submodules", "Merging by itself"); !got.Add {
		t.Errorf("%+v", got)
	}

	e.folder.unread = errors.New("fetch https://ada:hunter2@github.example/a.git failed")
	plain := repository(t, map[string]string{"go.mod": "module a\n", "a.go": "package a\n"})
	seen = says(plain, "plan", "What else this folder holds?")
	if strings.Contains(seen.Limits[0].Why, "hunter2") || e.connect(plain, seen).State != "waits" {
		t.Errorf("%+v", seen.Limits)
	}
	e.folder.held = errors.New("git is held off the project")
	says(root, "refused")
}

// What the forge does not allow is a question of its own, and one that cannot be asked is not known.
func TestTheForgeIsAskedForItsLimitsByItself(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, installed)
	limits := func(account string) answer {
		t.Helper()
		return e.read(e.Get("/connect/limits?path=" + url.QueryEscape(root) + "&account=" + account))
	}
	if got := limits("ada"); !slices.Equal(got.limited(), []string{"Merging", "Merging by itself?"}) || got.Limits[0].Why != `Commits into main\u202e have to be signed.` || got.Limits[0].Way == "" {
		t.Errorf("%+v", got.Limits)
	}
	if got := limits(""); !slices.Equal(got.limited(), []string{"Sending the work?"}) || strings.Contains(got.Limits[0].Why, "hunter2") {
		t.Errorf("%+v", got.Limits)
	}
	e.folder.held = errors.New("git is held off the project")
	if got := limits("ada"); !slices.Equal(got.limited(), []string{"Sending the work?"}) {
		t.Errorf("git held off: %+v", got.Limits)
	}
	if len(e.sender.connecting) == 0 || slices.Contains(e.sender.connecting, false) {
		t.Errorf("the connection was left out: %v", e.sender.connecting)
	}
}

// After a yes outside this page the folder is asked too, as it stands. One without a yes is not read.
func TestTheFolderIsAskedForItsLimitsToo(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, installed)
	gitIn(t, root, "update-index", "--add", "--cacheinfo", "160000,"+gitIn(t, root, "rev-parse", "HEAD")+",lib")
	gitIn(t, root, "commit", "-qm", "a module")
	says := func(when string, want ...string) answer {
		t.Helper()
		got := e.read(e.Get("/connect/limits?folder=yes&account=ada&path=" + url.QueryEscape(root)))
		if !slices.Equal(got.limited(), want) {
			t.Errorf("%s: %v, not %v", when, got.limited(), want)
		}
		return got
	}
	says("without a yes", "What else this folder holds?", "Merging", "Merging by itself?")
	e.trust(root)
	says("with one", "Submodules", "Merging by itself", "Merging", "Merging by itself?")
	e.folder.unread = errors.New("fetch https://ada:hunter2@github.example/a.git failed")
	got := says("read in part", "Submodules", "Merging by itself", "What else this folder holds?", "Merging", "Merging by itself?")
	if len(got.Limits) > 2 && strings.Contains(got.Limits[2].Why, "hunter2") {
		t.Errorf("%+v", got.Limits)
	}
	e.folder.held = errors.New("git is held off the project")
	says("git held off", "What else this folder holds?", "Sending the work?")
	if slices.Contains(e.sender.connecting, true) {
		t.Errorf("asked about a connection nobody makes: %v", e.sender.connecting)
	}
}

// A connection merged on origin and not pulled brings the checks that the folder has none of yet: it is read there, as
// Connect reads it.
func TestAFolderThatIsNotPulledIsAskedAsOriginHasIt(t *testing.T) {
	e := serve(t, false)
	root := repository(t, map[string]string{"go.mod": "module a\n", "a.go": "package a\n"})
	e.connect(root, e.look(root))
	gitIn(t, root, "update-ref", "refs/remotes/origin/main", "reel/attach")
	gitIn(t, root, "branch", "-D", "reel/attach")
	if got := e.look(root); got.State != "pull" || len(got.Limits) > 0 {
		t.Fatalf("%+v", got)
	}
	got := e.read(e.Get("/connect/limits?folder=yes&account=ada&path=" + url.QueryEscape(root)))
	if want := []string{"Merging", "Merging by itself?"}; !slices.Equal(got.limited(), want) {
		t.Errorf("%v, not %v", got.limited(), want)
	}
}

// A connection that was made can be given up without a yes: the branch that waits is said beside the
// question, and the forge is asked about it.
func TestABranchThatWaitsIsShownBesideTheQuestion(t *testing.T) {
	e := serve(t, false)
	root := jigs(t, installed)
	if got := e.connect(root, e.look(root)); got.State != "waits" {
		t.Fatalf("%+v", got)
	}
	e.Must(e.Engine.SetTrust(e.Ctx, "", root, false))
	seen := e.read(e.Get("/connect/look?path=" + url.QueryEscape(root)))
	if seen.State != "trust" || seen.Branch == nil || seen.Plan != nil {
		t.Errorf("%+v", seen)
	}
	if got := e.read(e.Get("/connect/request?path=" + url.QueryEscape(root))); got.Remote != "ours" {
		t.Errorf("the forge is not asked: %+v", got)
	}
	// With no branch there is nothing to take back.
	other := jigs(t, installed)
	e.Must(e.Engine.SetTrust(e.Ctx, "", other, false))
	if seen := e.read(e.Get("/connect/look?path=" + url.QueryEscape(other))); seen.State != "trust" || seen.Branch != nil {
		t.Errorf("%+v", seen)
	}
}
