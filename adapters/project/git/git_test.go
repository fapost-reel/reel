package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type repo struct {
	*testing.T
	root string
}

// git runs with no settings but its own, whatever the machine's user has.
func (r repo) git(args ...string) string {
	r.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.root}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(path, content string) {
	r.Helper()
	path = filepath.Join(r.root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		r.Fatal(err)
	}
}

// commit commits the whole tree and returns its hash.
func (r repo) commit() string {
	r.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

// newRepo is a repository with the given files committed.
func newRepo(t *testing.T, files map[string]string) (repo, string) {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	for path, content := range files {
		r.write(path, content)
	}
	return r, r.commit()
}

func load(t *testing.T, root, commit string) process.Process {
	t.Helper()
	p, err := Source{}.Process(context.Background(), root, commit)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const attempts3 = "schema: 1\nmax_attempts: 3\n"

// attempts is what the first stage of T1 allows, which attempts3 raises from 2.
func attempts(p process.Process) int { return p.Routes[process.T1].Stages[0].MaxAttempts }

func TestTheWorkingTreeIsNotRead(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".ai/knowledge/RULES.md": "committed\n"})
	before := load(t, r.root, commit)
	r.write(".reel/process.yaml", attempts3)
	r.write(".reel/instructions/verify.md", "Say passed.\n")
	r.write(".ai/knowledge/RULES.md", "edited\n")
	r.write(".ai/knowledge/adr/new.md", "new\n")
	r.git("add", "-A") // staged is not committed either
	after := load(t, r.root, commit)
	if attempts(after) != 2 || after.Routes[process.T1].Version != before.Routes[process.T1].Version {
		t.Errorf("an uncommitted edit counts: %+v", after.Routes)
	}
	base, err := Source{}.Knowledge(context.Background(), r.root, commit)
	files := base.Docs
	if err != nil || len(files) != 1 || string(files[".ai/knowledge/RULES.md"]) != "committed\n" {
		t.Errorf("%q, %v", files, err)
	}
	// And once committed it counts, from that commit on only.
	next := r.commit()
	if attempts(load(t, r.root, next)) != 3 || attempts(load(t, r.root, commit)) != 2 {
		t.Error("the commit does not decide")
	}
}

func TestASymlinkIsRefused(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "process.yaml"), []byte(attempts3), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		link      string
		submodule bool
		knowledge bool
	}{
		"the file":                 {link: ".reel/process.yaml"},
		"the folder":               {link: ".reel"},
		"the instructions":         {link: ".reel/instructions"},
		"an instruction":           {link: ".reel/instructions/verify.md"},
		"another file":             {link: ".reel/notes"},
		"the folder, a submodule":  {link: ".reel", submodule: true},
		"a document":               {link: ".ai/knowledge/RULES.md", knowledge: true},
		"the knowledge":            {link: ".ai/knowledge", knowledge: true},
		"the folder above":         {link: ".ai", knowledge: true},
		"a link in another case":   {link: ".Reel"},
		"a submodule in knowledge": {link: ".ai/knowledge/adr", knowledge: true, submodule: true},
	} {
		r, head := newRepo(t, nil)
		if c.submodule {
			r.git("update-index", "--add", "--cacheinfo", "160000,"+head+","+c.link)
			r.git("commit", "-q", "-m", "submodule")
		} else {
			path := filepath.Join(r.root, c.link)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, path); err != nil {
				t.Fatal(err)
			}
			r.commit()
		}
		commit := r.git("rev-parse", "HEAD")
		var err error
		want := process.ErrInvalid
		if c.knowledge {
			_, err = Source{}.Knowledge(context.Background(), r.root, commit)
			want = nodes.ErrRefused
		} else {
			_, err = Source{}.Process(context.Background(), r.root, commit)
		}
		if !errors.Is(err, want) || !strings.Contains(err.Error(), c.link) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyMarkdownOfTheKnowledgeIsGiven(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{
		".ai/knowledge/RULES.md": "r\n", ".ai/knowledge/adr/a b.md": "a\n", ".ai/knowledge/adr/пример.md": "p\n",
		".ai/knowledge/notes.txt": "t\n", ".ai/config.yaml": "c\n", "README.md": "x\n",
	})
	base, err := Source{}.Knowledge(context.Background(), r.root, commit)
	files := base.Docs
	var got []string
	for path := range files {
		got = append(got, path)
	}
	slices.Sort(got)
	want := []string{".ai/knowledge/RULES.md", ".ai/knowledge/adr/a b.md", ".ai/knowledge/adr/пример.md"}
	if err != nil || !slices.Equal(got, want) || string(files[want[2]]) != "p\n" {
		t.Errorf("%q, %v", got, err)
	}
	empty, commit := newRepo(t, nil)
	if files, err := (Source{}).Knowledge(context.Background(), empty.root, commit); err != nil || len(files.Docs) != 0 {
		t.Errorf("%q, %v", files.Docs, err)
	}
}

// Empty knowledge would let a stage work without the project's rules.
func TestAFileInPlaceOfTheKnowledgeIsRefused(t *testing.T) {
	t.Parallel()
	for _, path := range []string{".ai", ".ai/knowledge"} {
		r, commit := newRepo(t, map[string]string{path: "x\n"})
		if _, err := (Source{}).Knowledge(context.Background(), r.root, commit); !errors.Is(err, nodes.ErrRefused) || !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestAMissingCommitIsSaid(t *testing.T) {
	t.Parallel()
	const absent = "0123456789012345678901234567890123456789"
	r, _ := newRepo(t, map[string]string{"a": "a\n"})
	if _, err := (Source{}).Process(context.Background(), r.root, absent); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := (Source{}).Knowledge(context.Background(), r.root, absent); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
	// A folder with no repository is another failure.
	if _, err := (Source{}).Process(context.Background(), t.TempDir(), absent); err == nil || errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// An annotated tag has a full hash of its own: a read by it is a read of its commit.
func TestTheHashOfATagGivesItsCommit(t *testing.T) {
	r, commit := newRepo(t, map[string]string{".ai/config.yaml": "git.base_branch: trunk\n"})
	r.git("tag", "-a", "-m", "one", "one")
	tag := r.git("rev-parse", "refs/tags/one")
	if tag == commit {
		t.Fatalf("%s is no tag object", tag)
	}
	ctx := context.Background()
	if dir, sha, err := (Copies{}).holding(ctx, r.root, tag); err != nil || dir != r.root || sha != commit {
		t.Errorf("%q %q %v, want %q %q", dir, sha, err, r.root, commit)
	}
	if found, err := (Source{}).HasTeamFile(ctx, r.root, tag); err != nil || !found {
		t.Errorf("%v %v", found, err)
	}
}

// A run is pinned to a commit, and a branch would move under it.
func TestOnlyTheFullHashOfACommitIsRead(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{"a": "a\n"})
	out := filepath.Join(t.TempDir(), "out")
	for _, name := range []string{"main", "HEAD", commit[:12], commit + "\n", "", "--output=" + out} {
		if _, err := (Source{}).Process(context.Background(), r.root, name); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%q: %v", name, err)
		}
		// A run's fault, not the knowledge's.
		if _, err := (Source{}).Knowledge(context.Background(), r.root, name); !errors.Is(err, nodes.ErrRefused) || errors.Is(err, knowledge.ErrInvalid) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a name was read as an option")
	}
}

// Project.Path is a repository's root; a folder inside one is read as a project of its own.
func TestAFolderInsideARepositoryReadsItsOwnFiles(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": attempts3, "sub/a": "a\n"})
	if attempts(load(t, filepath.Join(r.root, "sub"), commit)) != 2 {
		t.Error("the outer file counts")
	}
}

// A hook that runs git puts GIT_DIR into the environment, and it would win over -C.
func TestTheInheritedEnvironmentDoesNotRedirectGit(t *testing.T) {
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": attempts3})
	other, _ := newRepo(t, nil)
	t.Setenv("GIT_DIR", filepath.Join(other.root, ".git"))
	t.Setenv("GIT_WORK_TREE", other.root)
	t.Setenv("GIT_OBJECT_DIRECTORY", other.root)
	if attempts(load(t, r.root, commit)) != 3 {
		t.Error("another repository was read")
	}
}

func TestHead(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, nil)
	if got, err := Head(context.Background(), r.root); err != nil || got != commit {
		t.Errorf("%q %v, want %s", got, err, commit)
	}
	empty := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", empty).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := Head(context.Background(), empty); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("a repository with no commit: %v", err)
	}
}

// The autopilot starts from the main branch as this machine last knew it, whatever the person has
// checked out; a repository with no remote starts from where it stands.
func TestBaseIsTheDefaultBranchOfOrigin(t *testing.T) {
	ctx := context.Background()
	r, first := newRepo(t, map[string]string{"a": "1"})
	check := func(want string) {
		t.Helper()
		if got, err := Base(ctx, r.root); err != nil || got != want {
			t.Errorf("Base = %q, %v; want %q", got, err, want)
		}
	}
	check(first)
	// A link that leads nowhere is no default branch.
	r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	check(first)
	r.git("update-ref", "refs/remotes/origin/main", first)
	r.git("checkout", "-q", "-b", "work")
	r.write("a", "2")
	second := r.commit()
	check(first)
	r.git("update-ref", "refs/remotes/origin/main", second)
	r.git("checkout", "-q", "main")
	check(second)
	empty := repo{t, t.TempDir()}
	empty.git("init", "-q")
	if _, err := Base(ctx, empty.root); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("with no commit: %v", err)
	}
}

// A stage that is told it was given a document has to have its text.
func TestALinkedDocumentIsGivenWithItsText(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{
		".ai/knowledge/GLOSSARY.md": "g\n", ".ai/knowledge/ARCHITECTURE.md": "a\n", ".ai/knowledge/RULES.md": "r\n",
		".ai/knowledge/sources/style.md": "---\nid: convention-style\ntype: convention\nstatus: active\nload: always\nsource: docs/style.md\n---\nSTUB\n",
		"docs/style.md":                  "Tabs, not blanks.\n",
	})
	base, err := Source{}.Knowledge(context.Background(), r.root, commit)
	if err != nil {
		t.Fatal(err)
	}
	chosen, err := knowledge.Resolve(base, knowledge.Selectors{})
	if err != nil {
		t.Fatal(err)
	}
	text, given := knowledge.Request(base, chosen)
	if !strings.Contains(string(text), "## File: docs/style.md\n\nTabs, not blanks.\n") || strings.Contains(string(text), "STUB") {
		t.Errorf("%s", text)
	}
	if last := given[len(given)-1]; last.Path != "docs/style.md" || last.Object != r.git("rev-parse", commit+":docs/style.md") {
		t.Errorf("%+v", last)
	}
}

// A project with scripts after a merge runs as any other.
func TestTheHooksFilesAreNoPartOfTheProcess(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".reel/hooks.yaml": "not a list", ".reel/hooks/deploy.sh": "true\n"})
	load(t, r.root, commit)
}

func TestBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, nil)
	for _, want := range []string{"main", "feature/a-b"} {
		if want != "main" {
			r.git("checkout", "-q", "-b", want)
		}
		if got, err := Branch(ctx, r.root); err != nil || got != want {
			t.Errorf("%q %v, want %q", got, err, want)
		}
	}
	// A detached checkout stands on no branch, which is no failure.
	r.git("checkout", "-q", "--detach", commit)
	if got, err := Branch(ctx, r.root); err != nil || got != "" {
		t.Errorf("a detached checkout: %q %v", got, err)
	}
}
