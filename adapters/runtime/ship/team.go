package ship

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// A change of the team's file, of the section of the board or of documents is sent the way a run's work is:
// built outside the tree, on a commit the forge has, as the person, and pushed to a branch of its own.
// The commit changes the files the person saw, to the bytes they were shown, and is built again the
// same after a restart.

// opened checks the folder and finds git, for a step of a change.
func opened(root string) (string, error) {
	if err := checkout(root); err != nil {
		return "", err
	}
	return program()
}

// HasOrigin reports whether the checkout has a remote named origin.
func (r *Runtime) HasOrigin(ctx context.Context, root string) (bool, error) {
	git, err := opened(root)
	if err != nil {
		return false, err
	}
	remotes, err := person(git, root).run(ctx, nil, "remote")
	if err != nil {
		return false, refuse(executors.Configuration, "%w", err)
	}
	return slices.Contains(strings.Fields(string(remotes)), "origin"), nil
}

// LocalDefault is the default branch as the checkout knows it, origin's as last fetched, else main or
// master, else the one that is checked out, and the commit at its tip: the person's branch of that
// name, or what was fetched where they have none.
func (r *Runtime) LocalDefault(ctx context.Context, root string) (string, string, error) {
	git, err := opened(root)
	if err != nil {
		return "", "", err
	}
	mine := source(git, root)
	at := func(ref string) string {
		tip, err := mine.text(ctx, "rev-parse", "--verify", "-q", ref+"^{commit}")
		if err != nil {
			return ""
		}
		return tip
	}
	var name string
	if head, err := mine.text(ctx, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"); err == nil {
		name = strings.TrimPrefix(head, "origin/")
	} else if at("refs/heads/main") != "" {
		name = "main"
	} else if at("refs/heads/master") != "" {
		name = "master"
	} else if name, err = mine.text(ctx, "symbolic-ref", "--short", "HEAD"); err != nil {
		return "", "", refuse(executors.Configuration, "%s has no branch checked out, so its default branch is not known: %w", root, err)
	}
	tip := at("refs/heads/" + name)
	if tip == "" {
		tip = at("refs/remotes/origin/" + name)
	}
	if tip == "" {
		return "", "", refuse(executors.Configuration, "%s has no commit on %s, its default branch: commit, then try again", root, name)
	}
	return name, tip, nil
}

type entry struct{ mode, object, path string }

func (e entry) regular() bool { return e.mode == "100644" || e.mode == "100755" }

// entries are those of a commit that git ls-tree lists.
func entries(ctx context.Context, g repo, args ...string) ([]entry, error) {
	out, err := g.run(ctx, nil, append([]string{"ls-tree", "-z", "--full-tree"}, args...)...)
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	var all []entry
	for line := range strings.SplitSeq(string(out), "\x00") {
		about, name, found := strings.Cut(line, "\t")
		if fields := strings.Fields(about); found && len(fields) == 3 {
			all = append(all, entry{fields[0], fields[2], name})
		}
	}
	return all, nil
}

// holding reads the repository that has the commit of the project at root.
func (r *Runtime) holding(ctx context.Context, root, commit string) (repo, error) {
	git, err := opened(root)
	if err != nil {
		return repo{}, err
	}
	if !fullCommit.MatchString(commit) {
		return repo{}, refuse(executors.Configuration, "%q is not the full hash of a commit", commit)
	}
	dir, err := r.Holding(ctx, root, commit)
	if err != nil {
		return repo{}, refuse(executors.Configuration, "the project has no commit %s: %w", commit, err)
	}
	return source(git, dir), nil
}

// wholeFiles are the files a change may also make new, and what each is where it cannot be taken.
var wholeFiles = map[string]error{settings.TeamFile: settings.ErrInvalid, process.ProjectPath: process.ErrInvalid}

// wholeEntry is one of the wholeFiles in a commit, with had false where there is none.
func wholeEntry(ctx context.Context, g repo, commit, file string) (e entry, had bool, err error) {
	// A link in place of the folder above would leave nothing to list, and say nothing.
	for _, name := range []string{path.Dir(file), file} {
		found, err := entries(ctx, g, commit, "--", name)
		if err != nil || len(found) == 0 {
			return entry{}, false, err
		}
		e = found[0]
		if name != file && e.mode != "040000" {
			return entry{}, false, fmt.Errorf("%w: %s is not a folder", wholeFiles[file], name)
		}
	}
	if !e.regular() {
		return entry{}, false, fmt.Errorf("%w: %s is not a regular file", wholeFiles[file], file)
	}
	return e, true, nil
}

// TeamFile is the team's file at a commit of the project.
func (r *Runtime) TeamFile(ctx context.Context, root, commit string) ([]byte, bool, error) {
	g, err := r.holding(ctx, root, commit)
	if err != nil {
		return nil, false, err
	}
	e, had, err := wholeEntry(ctx, g, commit, settings.TeamFile)
	if err != nil || !had {
		return nil, false, err
	}
	content, err := g.run(ctx, nil, "cat-file", "blob", e.object)
	if err != nil {
		return nil, false, refuse(executors.Configuration, "%w", err)
	}
	return content, true, nil
}

// scratchDir makes a folder of Reel's own for one piece of work; the caller removes it.
func (r *Runtime) scratchDir(prefix string) (string, error) {
	root := filepath.Join(r.Data, "ship")
	if !filepath.IsAbs(r.Data) {
		return "", refuse(executors.Configuration, "the runtime has no data directory")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", refuse(executors.Configuration, "%w", err)
	}
	dir, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", refuse(executors.Configuration, "%w", err)
	}
	return dir, nil
}

// atParent is the mode of a file of a commit after the change, once the file at the parent is found to
// be the one the change was worked out from.
func (r *Runtime) atParent(ctx context.Context, g repo, root, parent string, f nodes.FileEdit) (string, error) {
	moved := fmt.Errorf("%w: %s", nodes.ErrFileChanged, f.Path)
	var found entry
	var had bool
	var err error
	if wholeFiles[f.Path] != nil {
		if found, had, err = wholeEntry(ctx, g, parent, f.Path); err != nil {
			return "", err
		}
	} else {
		// A link on the way lists nothing below it, and one in its place is no regular file.
		all, err := entries(ctx, g, parent, "--", f.Path)
		if err != nil {
			return "", err
		}
		if had = len(all) == 1 && all[0].path == f.Path; had {
			if found = all[0]; !found.regular() {
				return "", refuse(executors.Validation, "%s is not a regular file", f.Path)
			}
		}
	}
	if had != f.Had {
		return "", moved
	}
	if !had {
		return "100644", nil
	}
	content, err := g.run(ctx, nil, "cat-file", "blob", found.object)
	if err != nil {
		return "", refuse(executors.Configuration, "%w", err)
	}
	if !bytes.Equal(content, f.Before) {
		return "", moved
	}
	return found.mode, nil
}

// built is the commit of a change in a repository of Reel's under dir.
func (r *Runtime) built(ctx context.Context, dir, root string, c nodes.Commit) (bare repo, sha string, who []string, err error) {
	// Whatever asks, a commit holds what nodes.Commit allows and nothing else.
	if err := c.Allowed(); err != nil {
		return bare, "", nil, refuse(executors.Validation, "%w", err)
	}
	g, err := r.holding(ctx, root, c.Parent)
	if err != nil {
		return bare, "", nil, err
	}
	modes := make([]string, len(c.Files))
	for i, f := range c.Files {
		if modes[i], err = r.atParent(ctx, g, root, c.Parent, f); err != nil {
			return bare, "", nil, err
		}
	}
	if bare, err = r.bareAt(ctx, g.program, dir, root, c.Parent); err != nil {
		return bare, "", nil, err
	}
	step := func(stdin []byte, args ...string) (string, error) {
		out, err := bare.run(ctx, bytes.NewReader(stdin), args...)
		if err != nil {
			return "", refuse(executors.Configuration, "%w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := step(nil, "read-tree", c.Parent); err != nil {
		return bare, "", nil, err
	}
	var paths []string
	for i, f := range c.Files {
		// No filter and no conversion: these are the bytes that were shown.
		blob, err := step(f.After, "hash-object", "-w", "--no-filters", "--stdin")
		if err != nil {
			return bare, "", nil, err
		}
		if _, err := step(nil, "update-index", "--add", "--cacheinfo", modes[i]+","+blob+","+f.Path); err != nil {
			return bare, "", nil, err
		}
		paths = append(paths, f.Path)
	}
	tree, err := step(nil, "write-tree")
	if err != nil {
		return bare, "", nil, err
	}
	if err := oneCase(ctx, bare, tree, paths); err != nil {
		return bare, "", nil, err
	}
	message := c.Message
	// Where it goes decides what is broken in it. A project with no forge keeps it as it is.
	if r.Forge != nil {
		switch repository, err := r.origin(ctx, g.program, root); {
		case err == nil:
			message = r.defused(repository, message)
		case !errors.Is(err, ErrNoRepository):
			return bare, "", nil, err
		}
	}
	sha, who, err = commitOn(ctx, g.program, bare, root, tree, message, c.At, c.Parent)
	return bare, sha, who, err
}

// Build is the hash of the commit of a change. Nothing of it stays or leaves.
func (r *Runtime) Build(ctx context.Context, root string, c nodes.Commit) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir, err := r.scratchDir("team-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	_, sha, _, err := r.built(ctx, dir, root, c)
	return sha, err
}

// with builds the recorded commit again and hands it to a step. A commit that does not come out as
// recorded, under another name or e-mail for one, is not sent.
func (r *Runtime) with(ctx context.Context, root string, c nodes.Commit, sha string, step func(context.Context, repo, []string) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir, err := r.scratchDir("team-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	bare, got, who, err := r.built(ctx, dir, root, c)
	if err != nil {
		return err
	}
	if got != sha {
		return refuse(executors.Validation, "the commit cannot be built again as it was recorded: has the name or e-mail git commits under changed?")
	}
	return step(ctx, bare, who)
}

// Keep makes the branch in the person's repository hold the commit. It moves no branch and writes no
// working file.
func (r *Runtime) Keep(ctx context.Context, root, branch string, c nodes.Commit, sha string, may func() error) error {
	return r.with(ctx, root, c, sha, func(ctx context.Context, bare repo, who []string) error {
		log := "reel: decisions on knowledge"
		switch c.Files[0].Path {
		case settings.TeamFile:
			log = "reel: the team's settings"
		case process.ProjectPath:
			log = "reel: the section of the board"
		}
		_, err := keepBranch(ctx, ctx, bare.program, newBranch{
			bare: bare, who: who, root: root, base: c.Parent, commit: sha, name: branch,
			log: log, begin: may,
		})
		return err
	})
}

// Approved are the bytes of the file of the hash, as git has them in the repository that holds the
// commit or in the project's own; had is false where it keeps them no more.
func (r *Runtime) Approved(ctx context.Context, root, commit, hash string) ([]byte, bool, error) {
	if !fullCommit.MatchString(hash) {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	g, err := r.holding(ctx, root, commit)
	if err != nil {
		return nil, false, err
	}
	for _, from := range []repo{g, source(g.program, root)} {
		out, err := from.run(ctx, strings.NewReader(hash+"\n"), "cat-file", "--batch-check=%(objecttype)")
		if err != nil {
			return nil, false, refuse(executors.Configuration, "%w", err)
		}
		if strings.TrimSpace(string(out)) != "blob" {
			continue
		}
		content, err := from.run(ctx, nil, "cat-file", "blob", hash)
		if err != nil {
			return nil, false, refuse(executors.Configuration, "%w", err)
		}
		return content, true, nil
	}
	return nil, false, nil
}

// forgeOf is where the work of the checkout goes, and as whom.
func (r *Runtime) forgeOf(ctx context.Context, root, account string) (forge.Repository, string, error) {
	if r.Forge == nil {
		return forge.Repository{}, "", refuse(executors.Configuration, "the runtime has no forge")
	}
	git, err := opened(root)
	if err != nil {
		return forge.Repository{}, "", err
	}
	repository, account, _, err := r.target(ctx, git, root, account)
	return repository, account, err
}

// Words are those of the forge of the checkout's origin, for a sentence a person reads. Where they
// cannot be told, the forge is called "origin".
func (r *Runtime) Words(ctx context.Context, root string) forge.Words {
	unknown := forge.Words{Service: "origin", Request: "pull request"}
	git, err := opened(root)
	if err != nil || r.Forge == nil {
		return unknown
	}
	repository, err := r.origin(ctx, git, root)
	if err != nil {
		return unknown
	}
	return r.Forge.Words(repository)
}

// Repository is the one on the forge that the checkout's origin names.
func (r *Runtime) Repository(ctx context.Context, root string) (forge.Repository, error) {
	git, err := opened(root)
	if err != nil {
		return forge.Repository{}, err
	}
	return r.origin(ctx, git, root)
}

// Accounts are the logins known on this machine for the forge of the checkout's origin, and that
// forge's words.
func (r *Runtime) Accounts(ctx context.Context, root string) ([]string, forge.Words, error) {
	repository, err := r.Repository(ctx, root)
	if err != nil {
		return nil, forge.Words{}, err
	}
	logins, err := r.Forge.Accounts(ctx, repository)
	return logins, r.Forge.Words(repository), err
}

// Push sends the commit to its branch on the forge, never by force. A branch that holds it is left.
func (r *Runtime) Push(ctx context.Context, root, account, branch string, c nodes.Commit, sha string, may func() error) error {
	repository, account, err := r.forgeOf(ctx, root, account)
	if err != nil {
		return err
	}
	return r.with(ctx, root, c, sha, func(ctx context.Context, bare repo, _ []string) error {
		there := r.remote(bare.program, bare.dir, repository, account)
		held, err := there.head(ctx, branch)
		if err != nil || held == sha {
			return err
		}
		_, err = pushBranch(ctx, ctx, there, sha, branch, "", may)
		return err
	})
}

// Open returns the pull request of the branch, opened if there is none.
func (r *Runtime) Open(ctx context.Context, root, account string, p forge.NewPullRequest, may func() error) (forge.PullRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, account, err := r.forgeOf(ctx, root, account)
	if err != nil {
		return forge.PullRequest{}, err
	}
	p.Title, p.Body = r.defused(repository, p.Title), r.defused(repository, p.Body)
	return r.openPull(ctx, repository, account, p, may)
}

// BranchOnForge reports whether the repository the checkout's work goes to has a branch of the name,
// or branches below it.
func (r *Runtime) BranchOnForge(ctx context.Context, root, account, name string) (bool, error) {
	tips, err := r.BranchTipsOnForge(ctx, root, account, name)
	return len(tips) > 0, err
}

// BranchTipsOnForge are those branches, as the forge has them now, with the commits at their tips.
func (r *Runtime) BranchTipsOnForge(ctx context.Context, root, account, name string) ([]nodes.Tip, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, account, err := r.forgeOf(ctx, root, account)
	if err != nil {
		return nil, err
	}
	git, err := opened(root)
	if err != nil {
		return nil, err
	}
	there := r.remote(git, "/", repository, account)
	wanted := "refs/heads/" + name
	listing, args := there.git("ls-remote", there.address, wanted, wanted+"/*")
	out, err := listing.run(ctx, nil, args...)
	if err != nil {
		return nil, there.explained(err)
	}
	var tips []nodes.Tip
	for line := range strings.SplitSeq(string(out), "\n") {
		// A pattern matches the ends of longer names too.
		if commit, ref, _ := strings.Cut(line, "\t"); ref == wanted || strings.HasPrefix(ref, wanted+"/") {
			tips = append(tips, nodes.Tip{Name: strings.TrimPrefix(ref, "refs/heads/"), Commit: commit})
		}
	}
	return tips, nil
}

// MergeUnchecked merges the pull request of a change the person saw in full, also where no check runs.
func (r *Runtime) MergeUnchecked(ctx context.Context, root, account string, pull artifacts.PullRequestContent) error {
	repository, account, _, err := r.at(ctx, root, account, pull)
	if err != nil {
		return err
	}
	return r.Forge.MergeUnchecked(ctx, repository, account, pull.Number, pull.Commit)
}

// Ended is the pull request of the branch with the commit that is over: merged before closed. None
// is said to be while one of the branch is open, which Open then returns.
func (r *Runtime) Ended(ctx context.Context, root, account, head, commit string) (forge.PullRequest, bool, bool, error) {
	return r.ended(ctx, root, account, head, commit, "")
}

// MergedInto reports whether a pull request of the branch with the commit was merged into base.
func (r *Runtime) MergedInto(ctx context.Context, root, account, head, commit, base string) (bool, error) {
	if base == "" {
		return false, nil
	}
	_, merged, _, err := r.ended(ctx, root, account, head, commit, base)
	return merged, err
}

// ended is Ended, where a merge counts only into the branch into, any for "".
func (r *Runtime) ended(ctx context.Context, root, account, head, commit, into string) (forge.PullRequest, bool, bool, error) {
	var none, closed forge.PullRequest
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, account, err := r.forgeOf(ctx, root, account)
	if err != nil {
		return none, false, false, err
	}
	// An open one is not asked about: that reads its checks too, and nothing here depends on them.
	if _, found, err := r.Forge.Find(ctx, repository, account, head); err != nil || found {
		return none, false, false, err
	}
	all, err := r.Forge.All(ctx, repository, account, head)
	if err != nil {
		return none, false, false, err
	}
	var merged forge.PullRequest
	for _, pr := range all {
		state, err := r.Forge.State(ctx, repository, account, pr.Number, nil)
		switch {
		// A forge that answers for none that is open: it opened again after the look above.
		case errors.Is(err, forge.ErrRefused):
			return none, false, false, nil
		case err != nil:
			return none, false, false, err
		case !state.Merged && !state.Closed:
			return none, false, false, nil
		case state.Head != commit:
		case state.Merged && (into == "" || state.Base == into):
			merged = pr
		default:
			closed = pr
		}
	}
	if merged != none {
		return merged, true, true, nil
	}
	return closed, false, closed != none, nil
}

// Carried says of each path whether git ignores it in a tree of the commit, as the tree of an
// autopilot run will, and whether the project's folder holds it. The rules are the commit's alone:
// neither what the checkout has not committed nor its own exclude file.
func (r *Runtime) Carried(ctx context.Context, root, commit string, paths []string) ([]settings.CarryPath, error) {
	g, err := r.holding(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	all, err := entries(ctx, g, "-r", commit)
	if err != nil {
		return nil, err
	}
	dir, err := r.scratchDir("ignore-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tree := repo{program: g.program, dir: dir, env: isolated(os.DevNull)}
	if _, err := tree.run(ctx, nil, "init", "-q", "--template=", dir); err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	for _, e := range all {
		if path.Base(e.path) != ".gitignore" || !e.regular() || !filepath.IsLocal(e.path) {
			continue
		}
		content, err := g.run(ctx, nil, "cat-file", "blob", e.object)
		if err != nil {
			return nil, refuse(executors.Configuration, "%w", err)
		}
		if err := place(dir, e.path, content); err != nil {
			return nil, refuse(executors.Configuration, "%w", err)
		}
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	out := []settings.CarryPath{}
	for _, name := range paths {
		p := settings.CarryPath{Path: name}
		if !filepath.IsLocal(name) {
			p.Why = "it is no path inside the repository"
			out = append(out, p)
			continue
		}
		// A link is carried as what it leads to.
		info, err := os.Stat(filepath.Join(real, name))
		p.Present = err == nil
		leads, linked := filepath.EvalSymlinks(filepath.Join(real, name))
		rel, outside := filepath.Rel(real, leads)
		switch {
		case linked == nil && (outside != nil || !filepath.IsLocal(rel)):
			p.Why = "it leads out of the repository"
		case settings.HoldsOwnFile(name) || linked == nil && (rel == "." || settings.HoldsOwnFile(filepath.ToSlash(rel))):
			p.Why = "it holds your own settings of Jig, " + settings.OwnFile + ", which Reel never copies into the tree of a run"
		case slices.ContainsFunc(all, func(e entry) bool {
			return e.path == name || strings.HasPrefix(e.path, name+"/") || strings.HasPrefix(name, e.path+"/")
		}):
			p.Why = "the commit already has it"
		default:
			// What is not there is taken for a folder, as what is usually carried is one.
			if p.Present && !info.IsDir() {
				err = place(dir, name, nil)
			} else {
				err = os.MkdirAll(filepath.Join(dir, name), 0o700)
			}
			if err != nil {
				return nil, refuse(executors.Configuration, "%w", err)
			}
			_, err = tree.run(ctx, nil, "check-ignore", "-q", "--", "./"+name)
			var exit *exec.ExitError
			switch {
			case err == nil:
				p.Ignored = true
			case ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1:
				p.Why = "git does not ignore it, so it would go into a run's change: add it to .gitignore and commit that first"
			default:
				return nil, refuse(executors.Configuration, "%w", err)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// place writes a file of the folder in which what git ignores is asked.
func place(dir, name string, content []byte) error {
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	return os.WriteFile(full, content, 0o600)
}

// How far into the project's folder packages are looked for, and among how many folders.
const (
	foundDepth   = 4
	foundFolders = 5000
)

// Found are the folders of packages in the project's folder that git ignores, for a person to carry.
// Neither they nor .git are looked into, and the search is bounded.
func (r *Runtime) Found(ctx context.Context, root, commit string) ([]string, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	var there []string
	folders := 0
	err = filepath.WalkDir(real, func(at string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			// What cannot be read holds nothing to suggest.
			return nil
		case !d.IsDir() || at == real:
			return nil
		case d.Name() == ".git":
			return fs.SkipDir
		}
		if folders++; folders > foundFolders {
			return fs.SkipAll
		}
		name, err := filepath.Rel(real, at)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if d.Name() == "node_modules" || d.Name() == "vendor" {
			there = append(there, name)
			return fs.SkipDir
		}
		if strings.Count(name, "/")+1 >= foundDepth {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	said, err := r.Carried(ctx, root, commit, there)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range said {
		if p.Ignored {
			out = append(out, p.Path)
		}
	}
	slices.Sort(out)
	return out, nil
}
