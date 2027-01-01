package ship

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	projectgit "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
)

// partedWorld is a world whose pull request and default branch changed the same places.
type partedWorld struct {
	*world
	pull artifacts.PullRequestContent
	main string
}

// onto commits what edit does to a branch of origin, from another one, in the node's clone.
func (w *world) onto(branch, from, title string, edit func(dir string)) string {
	w.t.Helper()
	git(w.t, w.node, "fetch", "-q", w.origin, from)
	git(w.t, w.node, "checkout", "-qf", "--detach", "FETCH_HEAD")
	edit(w.node)
	git(w.t, w.node, "add", "-A")
	git(w.t, w.node, "commit", "-qm", title)
	git(w.t, w.node, "push", "-q", w.origin, "HEAD:refs/heads/"+branch)
	return git(w.t, w.node, "rev-parse", "HEAD")
}

func newParted(t *testing.T, mine, theirs func(w *world, dir string)) *partedWorld {
	t.Helper()
	w := newWorld(t)
	w.ship.Copies = projectgit.Copies{Dir: filepath.Join(w.ship.Data, "bases")}
	commit := w.onto(branch, "main", "the task", func(dir string) { mine(w, dir) })
	main := w.onto("main", "main", "Another task went first", func(dir string) { theirs(w, dir) })
	pr := forge.PullRequest{URL: "https://github.com/owner/name/pull/1", Number: 1}
	w.forge.pulls[branch] = pr
	return &partedWorld{w, artifacts.PullRequestContent{URL: pr.URL, Number: 1, Branch: branch, Commit: commit}, main}
}

// oneLine parts on the one line both sides rewrote.
func oneLine(t *testing.T) *partedWorld {
	t.Helper()
	return newParted(t, func(w *world, dir string) { write(w.t, dir, "code.go", "package a\n\n// mine\n") },
		func(w *world, dir string) { write(w.t, dir, "code.go", "package a\n\n// theirs\n") })
}

func (p *partedWorld) conflict() (artifacts.Joined, error) {
	return p.ship.Conflict(context.Background(), p.person, "ada", p.pull, "main")
}

// resolved is a ship of the resolution that edit makes in main's tree.
func (p *partedWorld) resolved(edit func(dir string), report string) executors.Request {
	p.t.Helper()
	joined, err := p.conflict()
	if err != nil {
		p.t.Fatal(err)
	}
	content, err := artifacts.EncodeConflict(joined.Conflict)
	if err != nil {
		p.t.Fatal(err)
	}
	git(p.t, p.node, "checkout", "-qf", "--detach", p.main)
	edit(p.node)
	p.base = p.main
	change := p.snapshot("Kept both.\n\n## Conflicts\n" + report)
	req := p.request(change, change)
	req.Inputs = append(req.Inputs, executors.Input{Kind: artifacts.Conflict, Content: content})
	req.Run.Reach = reach.Merge
	return req
}

const keptBoth = "- code.go | their line | my line\n"

func (p *partedWorld) both(dir string) {
	write(p.t, dir, "code.go", "package a\n\n// theirs\n// mine\n")
}

// Each kind of conflict is named with its file, and the merged tree lies in a patch from main's tip.
func TestAConflictNamesItsFilesAndBothSides(t *testing.T) {
	t.Parallel()
	p := newParted(t, func(w *world, dir string) {
		write(w.t, dir, "code.go", "package a\n\n// mine\n")
		write(w.t, dir, "bin", "\x00mine")
		write(w.t, dir, "crlf.txt", "a\r\nb\r\nmine\r\n")
		git(w.t, dir, "rm", "-q", "old.txt")
		git(w.t, dir, "mv", "moving.txt", "mine.txt")
		write(w.t, dir, "only-mine.txt", "x\n")
	}, func(w *world, dir string) {
		write(w.t, dir, "code.go", "package a\n\n// theirs\n")
		write(w.t, dir, "bin", "\x00theirs")
		write(w.t, dir, "crlf.txt", "theirs\r\na\r\nb\r\n")
		write(w.t, dir, "old.txt", "edited\n")
		git(w.t, dir, "mv", "moving.txt", "theirs.txt")
	})
	before := dotGit(t, p.world)
	j, err := p.conflict()
	if err != nil {
		t.Fatal(err)
	}
	c := j.Conflict
	if c.Commit != p.pull.Commit || c.Main != p.main || c.Parted != p.base || c.Number != 1 || c.URL != p.pull.URL || c.Branch != branch || c.Into != "main" {
		t.Errorf("%+v", c)
	}
	kinds := map[string]string{}
	for _, f := range c.Files {
		kinds[f.Path] = f.Kind
	}
	for path, kind := range map[string]string{"code.go": "contents", "bin": "binary", "old.txt": "modify/delete", "moving.txt": "rename/rename"} {
		if !strings.Contains(kinds[path], kind) {
			t.Errorf("%s: %q in %v", path, kinds[path], kinds)
		}
	}
	// A file git joined by itself is shown too, for both sides changed it.
	at := slices.IndexFunc(c.Both, func(b artifacts.BothChanged) bool { return b.Path == "crlf.txt" })
	if at < 0 || !strings.Contains(c.Both[at].Task, "+mine") || !strings.Contains(c.Both[at].Main, "+theirs") {
		t.Errorf("both: %+v", c.Both)
	}
	joined := func(name string) bool {
		return slices.ContainsFunc(c.Joined, func(f artifacts.JoinedFile) bool { return f.Path == name && f.Mark != "" })
	}
	if !joined("only-mine.txt") || !joined("crlf.txt") || !slices.Equal(c.Merged, []string{"Another task went first"}) {
		t.Errorf("joined %v, merged %v", c.Joined, c.Merged)
	}
	git(t, p.node, "checkout", "-qf", "--detach", p.main)
	patch := filepath.Join(t.TempDir(), "patch")
	if err := os.WriteFile(patch, []byte(j.Patch), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, p.node, "apply", "--index", patch)
	if got := git(t, p.node, "show", ":code.go"); !strings.Contains(got, "<<<<<<< "+p.pull.Commit) || !strings.Contains(got, ">>>>>>> "+p.main) {
		t.Errorf("no markers: %q", got)
	}
	// The tree git merged, taken as a stage's work is, differs from what git merged in nothing.
	p.base = p.main
	taken, err := artifacts.ParseChange([]byte(p.snapshot("as git left it")))
	if err != nil {
		t.Fatal(err)
	}
	if got := artifacts.Unaccounted(c, taken); len(got.Dropped)+len(got.Otherwise)+len(got.Outside) != 0 {
		t.Errorf("the same tree is told apart: %+v", got)
	}
	unchanged(t, p.world, before)
}

func TestACleanMergeAndAForeignCommitGiveNoConflict(t *testing.T) {
	t.Parallel()
	clean := newParted(t, func(w *world, dir string) { write(w.t, dir, "mine.txt", "x\n") },
		func(w *world, dir string) { write(w.t, dir, "theirs.txt", "y\n") })
	_, err := clean.conflict()
	if err == nil || errors.Is(err, forge.ErrRefused) || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("a clean merge: %v", err)
	}
	// A commit on top of the run's own: that one is still there, and the branch is not the run's.
	p := oneLine(t)
	theirs := p.onto(branch, branch, "somebody's", func(dir string) { write(t, dir, "extra.txt", "x\n") })
	if _, err := p.conflict(); !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), theirs) {
		t.Errorf("a foreign commit: %v", err)
	}
	gone := oneLine(t)
	git(t, gone.origin, "update-ref", "-d", "refs/heads/"+branch)
	if _, err := gone.conflict(); !errors.Is(err, forge.ErrRefused) {
		t.Errorf("no branch: %v", err)
	}
}

// A resolution goes onto the branch as a merge of the two, without force and into the request that
// is there, and a repeat comes to the same commit.
func TestAResolutionIsShippedIntoTheSameRequest(t *testing.T) {
	t.Parallel()
	p := oneLine(t)
	req := p.resolved(p.both, keptBoth)
	req.Run.Notes = []string{"Not proven here: AC-02: the sum."}
	shown, err := p.ship.Preview(context.Background(), req)
	if err != nil || shown.Title != "" || shown.Body != "" {
		t.Fatalf("%v: %+v", err, shown)
	}
	result, _ := run(t, p.ship, req)
	pr := completed(t, result)
	now := p.onOrigin()
	if pr.Commit != now || now != shown.Commit || pr.Number != 1 || pr.URL != p.pull.URL || len(p.forge.opened) != 0 {
		t.Fatalf("%+v, the branch holds %s, opened %v", pr, now, p.forge.opened)
	}
	if got := git(t, p.origin, "log", "-1", "--format=%P|%an|%s", now); got != p.pull.Commit+" "+p.main+"|Ada Person|Merge main into "+branch {
		t.Errorf("%q", got)
	}
	if got := git(t, p.origin, "log", "-1", "--format=%b", now); !strings.Contains(got, "## Conflicts\n- code.go | their line | my line") {
		t.Errorf("the message: %q", got)
	} else if !strings.Contains(got, "## Notes\n- Not proven here: AC-02: the sum.") {
		t.Errorf("what was left unchecked is not told: %q", got)
	}
	again, _ := run(t, p.ship, req)
	if got := completed(t, again); got.Commit != now || p.onOrigin() != now || len(p.forge.opened) != 0 {
		t.Errorf("a repeat: %+v", got)
	}
	// The answer was lost and the request merged since: the work was sent, and that is what is said.
	p.forge.over = map[int]forge.State{1: {Merged: true}}
	again, _ = run(t, p.ship, req)
	if got := completed(t, again); got.Commit != now || got.Number != 1 || p.onOrigin() != now {
		t.Errorf("a repeat after the merge: %+v", got)
	}
}

func TestAResolutionSendsNothingWhereItMayNot(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		report string
		edit   func(p *partedWorld) func(string)
		spoil  func(p *partedWorld)
		say    string
		// kind is Validation where none is named: a fault of the settings would suspend the project's
		// autopilot, and only the account, which every run needs, is one.
		kind executors.ErrorKind
		ask  func(p *partedWorld, req *executors.Request)
	}{
		"no line for the file": {report: "None.\n", say: "code.go"},
		"a marker in the text": {edit: func(p *partedWorld) func(string) {
			return func(dir string) { write(p.t, dir, "code.go", "package a\n<<<<<<< "+p.pull.Commit+"\n") }
		}, say: "code.go"},
		// Only the lines of the change tell one that does not name this merge.
		"a marker of another name": {edit: func(p *partedWorld) func(string) {
			return func(dir string) { write(p.t, dir, "code.go", "package a\n<<<<<<< HEAD\n// mine\n") }
		}, say: "code.go"},
		// git shows no lines of such a file, so only its bytes tell.
		"a marker in a file that is no text": {edit: func(p *partedWorld) func(string) {
			return func(dir string) {
				p.both(dir)
				write(p.t, dir, "other.dat", "\x00\n>>>>>>> "+p.main+"\n")
			}
		}, say: "other.dat"},
		"a commit of somebody's": {spoil: func(p *partedWorld) {
			p.onto(branch, branch, "somebody's", func(dir string) { write(p.t, dir, "extra.txt", "x\n") })
		}, say: "another commit"},
		"the branch is deleted":   {spoil: func(p *partedWorld) { git(p.t, p.origin, "update-ref", "-d", "refs/heads/"+branch) }},
		"the request is closed":   {spoil: func(p *partedWorld) { p.forge.over = map[int]forge.State{1: {Closed: true}} }, say: "open"},
		"the request is merged":   {spoil: func(p *partedWorld) { p.forge.over = map[int]forge.State{1: {Merged: true}} }, say: "open"},
		"the account is gone":     {spoil: func(p *partedWorld) { p.forge.accounts = nil }, kind: executors.Authentication},
		"no name to commit under": {spoil: func(p *partedWorld) { git(p.t, p.person, "config", "user.name", "") }, say: "user.name"},
		"the level is commit":     {ask: func(_ *partedWorld, req *executors.Request) { req.Run.Reach = reach.Commit }, say: "level"},
		"another branch":          {ask: func(_ *partedWorld, req *executors.Request) { req.Run.Branch = "reel/other" }, say: "not of this run"},
		"another base": {ask: func(p *partedWorld, req *executors.Request) {
			last := &req.Inputs[len(req.Inputs)-1]
			c, err := artifacts.ParseConflict(last.Content)
			if err != nil {
				p.t.Fatal(err)
			}
			c.Main = c.Parted
			if last.Content, err = artifacts.EncodeConflict(c); err != nil {
				p.t.Fatal(err)
			}
		}, say: "not of this run"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := oneLine(t)
			edit, report := p.both, keptBoth
			if c.edit != nil {
				edit = c.edit(p)
			}
			if c.report != "" {
				report = c.report
			}
			req := p.resolved(edit, report)
			if c.spoil != nil {
				c.spoil(p)
			}
			if c.ask != nil {
				c.ask(p, &req)
			}
			held := p.onOrigin()
			result, _ := run(t, p.ship, req)
			if c.kind == "" {
				c.kind = executors.Validation
			}
			failedAs(t, name, result, c.kind, c.say)
			if p.onOrigin() != held || len(p.forge.opened) != 0 {
				t.Errorf("sent: the branch holds %q, held %q, opened %v", p.onOrigin(), held, p.forge.opened)
			}
		})
	}
}

// The push is no force: a commit that arrives between the last look and it stays.
func TestAResolutionLeavesACommitThatCameBeforeThePush(t *testing.T) {
	t.Parallel()
	p := oneLine(t)
	req := p.resolved(p.both, keptBoth)
	theirs := ""
	p.forge.find = func(context.Context) error {
		theirs = p.onto(branch, branch, "somebody's", func(dir string) { write(t, dir, "extra.txt", "x\n") })
		return nil
	}
	result, _ := run(t, p.ship, req)
	if result.Status != executors.Failed || theirs == "" || p.onOrigin() != theirs || len(p.forge.opened) != 0 {
		t.Errorf("%s: %s; the branch holds %s, theirs is %s", result.Status, result.Failure.Message, p.onOrigin(), theirs)
	}
	if result.Failure.Kind == executors.Configuration {
		t.Errorf("a fault of the settings: %s", result.Failure.Message)
	}
}

// Git says of a folder split in two no file is unmerged, and writes that kind in a form of its own.
func TestAConflictOfFoldersIsNamed(t *testing.T) {
	t.Parallel()
	tree := strings.Repeat("a", 40)
	split := "1\x00d\x00CONFLICT(directory rename unclear split)\x00CONFLICT (directory rename split): d\n\x00"
	_, files, err := unsettled(tree + "\x00\x00" + split)
	if err != nil || len(files) != 1 || files[0] != (artifacts.ConflictFile{Path: "d", Kind: "directory rename unclear split"}) {
		t.Errorf("alone: %v %+v", err, files)
	}
	_, files, err = unsettled(tree + "\x00100644 " + tree + " 1\tcode.go\x00\x001\x00code.go\x00CONFLICT (contents)\x00words\x00" + split)
	if err != nil || len(files) != 2 || files[0].Path != "code.go" || files[1].Path != "d" {
		t.Errorf("beside another: %v %+v", err, files)
	}
}

// Two lines of a file in another encoding must not be told as one: the file is named as not counted.
func TestAFileOfAnotherEncodingIsNotCounted(t *testing.T) {
	t.Parallel()
	p := newParted(t, func(w *world, dir string) { write(w.t, dir, "code.go", "\xd1\xf2\xee\n") },
		func(w *world, dir string) { write(w.t, dir, "code.go", "\xc4\xe2\xe0\n") })
	j, err := p.conflict()
	if err != nil {
		t.Fatal(err)
	}
	if got := artifacts.Unaccounted(j.Conflict, artifacts.ChangeContent{}); !slices.Equal(got.Uncounted, []string{"code.go"}) {
		t.Errorf("%+v", got)
	}
}

// Random edits, moves and renames of both sides and random resolutions of them: a file in conflict is
// either named as not counted, or every line its count is sure to lack or to have back is named.
func TestARandomLossIsNamedOrItsFileIsNotCounted(t *testing.T) {
	t.Parallel()
	const files, folders = 600, 40
	dice := rand.New(rand.NewSource(68))
	letter := func() string { return string(rune('a' + dice.Intn(7))) }
	edit := func(in []string) (out []string) {
		for _, line := range in {
			switch dice.Intn(8) {
			case 0:
			case 1:
				out = append(out, letter())
			case 2:
				out = append(out, line, letter())
			default:
				out = append(out, line)
			}
		}
		// A block that is taken from one place and put in another.
		if len(out) > 3 && dice.Intn(3) == 0 {
			from := dice.Intn(len(out) - 2)
			block := slices.Clone(out[from : from+2])
			out = slices.Delete(out, from, from+2)
			out = slices.Insert(out, dice.Intn(len(out)+1), block...)
		}
		return out
	}
	// A state is the files of one tree by name.
	type state map[string][]string
	diff := func(from, to state, args ...string) map[string]string {
		dir := t.TempDir()
		for side, files := range map[string]state{"a": from, "b": to} {
			if err := os.Mkdir(filepath.Join(dir, side), 0o700); err != nil {
				t.Fatal(err)
			}
			for name, lines := range files {
				write(t, filepath.Join(dir, side), name, strings.Join(append(slices.Clone(lines), ""), "\n"))
			}
		}
		// It says 1 where the two differ.
		said, _ := tryGit(dir, "", append(append([]string{"diff", "--no-index", "--no-prefix", "--full-index"}, args...), "a", "b")...)
		// Of two folders, unlike two trees, it names a renamed file with its folder.
		said = strings.NewReplacer("\nrename from a/", "\nrename from ", "\nrename to b/", "\nrename to ").Replace(said)
		out := map[string]string{"": said}
		maps.Copy(out, artifacts.PatchByFile(said))
		return out
	}
	count := func(lines []string, line string) (n int) {
		for _, l := range lines {
			if l == line {
				n++
			}
		}
		return n
	}
	counted, lost := 0, 0
	check := func(where string, names []string, base, task, main, result state, joined string) {
		t.Helper()
		did, done := diff(base, task, "--no-renames"), diff(base, main, "--no-renames")
		c := artifacts.ConflictContent{}
		for _, name := range names {
			if did[name] != "" && done[name] != "" {
				c.Files = append(c.Files, artifacts.ConflictFile{Path: name})
				c.Both = append(c.Both, artifacts.BothChanged{Path: name, Task: did[name], Main: done[name]})
			}
		}
		got := artifacts.Unaccounted(c, artifacts.ChangeContent{Patch: diff(main, result, joined)[""]})
		for _, f := range c.Both {
			if slices.Contains(got.Uncounted, f.Path) {
				continue
			}
			counted++
			for i := range 7 {
				line := string(rune('a' + i))
				b, p, m, r := count(base[f.Path], line), count(task[f.Path], line), count(main[f.Path], line), count(result[f.Path], line)
				wrong := r < b && p == b && m == b
				switch {
				case p >= b && m >= b && p+m > 2*b:
					// Two equal additions may be one edit.
					wrong = r < max(p, m)
				case p <= b && m <= b && p+m < 2*b:
					wrong = r > min(p, m)
				case p != b || m != b:
					wrong = r != p+m-b
				}
				if !wrong {
					continue
				}
				lost++
				if !slices.ContainsFunc(got.Lost, func(l artifacts.Lost) bool { return l.Path == f.Path && l.Line == line }) {
					t.Errorf("%s %s: nothing is said of %q: base %v, task %v, main %v, result %v; named %+v",
						where, f.Path, line, base[f.Path], task[f.Path], main[f.Path], result[f.Path], got.Lost)
				}
			}
		}
	}
	random := func() (out []string) {
		for range 3 + dice.Intn(9) {
			out = append(out, letter())
		}
		return out
	}
	resolve := func(task, main []string) []string {
		return [][]string{edit(main), edit(task), main, task, slices.Concat(task, main)}[dice.Intn(5)]
	}

	base, task, main, result := state{}, state{}, state{}, state{}
	var names []string
	for i := range files {
		name := strconv.Itoa(i) + ".txt"
		names = append(names, name)
		base[name] = random()
		task[name], main[name] = edit(base[name]), edit(base[name])
		result[name] = resolve(task[name], main[name])
	}
	check("files", names, base, task, main, result, "--no-renames")

	// Each side deletes, renames or edits two files that may be equal, and so does the resolution.
	turn := func(in state) state {
		out := maps.Clone(in)
		for _, name := range slices.Sorted(maps.Keys(in)) {
			switch dice.Intn(4) {
			case 0:
				delete(out, name)
			case 1:
				out["new-"+name] = edit(in[name])
				delete(out, name)
			default:
				out[name] = edit(in[name])
			}
		}
		return out
	}
	for i := range folders {
		base := state{"f.txt": slices.Concat(random(), random())}
		if base["h.txt"] = slices.Clone(base["f.txt"]); dice.Intn(2) == 0 {
			base["h.txt"] = random()
		}
		task, main := turn(base), turn(base)
		result := maps.Clone([]state{task, main, turn(task), turn(main)}[dice.Intn(4)])
		check(fmt.Sprintf("folder %d", i), slices.Sorted(maps.Keys(base)), base, task, main, result, "--find-renames")
	}
	if counted < files/5 || lost < files/5 {
		t.Errorf("the trial tries little: %d files counted, %d lines lost", counted, lost)
	}
	t.Logf("%d files counted, %d lines lost", counted, lost)
}
