package git

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// BranchOf says how far the connection of the project at root is, whatever is checked out there. It
// refuses nothing: an error is what git could not answer.
func BranchOf(ctx context.Context, root string) (attach.Branch, error) {
	a := &asking{ctx: ctx, root: root}
	var b attach.Branch
	name, found := defaultBranch(a.text)
	if !found {
		name = strings.TrimPrefix(a.text("symbolic-ref", "-q", "HEAD"), "refs/heads/")
	}
	b.On = name
	b.Tip = a.commit("refs/heads/" + name)
	b.Board = b.Tip != "" && a.describesBoard(b.Tip)
	origin := a.commit("refs/remotes/origin/" + name)
	commit := a.commit("refs/heads/" + attach.AttachBranch)
	switch {
	case a.connected(b.Tip):
		b.State = attach.Connected
	// An origin that the folder has passed says nothing: what was connected there is taken back here.
	case a.connected(origin) && !a.ancestor(origin, b.Tip):
		b.State, b.Origin = attach.Pull, origin
	case commit == "":
		b.State = attach.BranchNone
	default:
		a.ours(&b, commit)
	}
	if a.failed != nil {
		return attach.Branch{}, a.failed
	}
	return b, nil
}

// The messages of the two commits that connect a folder. By them, with the rest, one is known later.
const (
	connectSubject = "Run the project with Reel in place of Jig"
	beginSubject   = "Run the project with Reel"
)

const attachRef = "refs/heads/" + attach.AttachBranch

// Empty reports whether the repository holds no commit: HEAD names none and there is no ref.
func Empty(ctx context.Context, root string) (bool, error) {
	if _, err := Head(ctx, root); !errors.Is(err, nodes.ErrNotFound) {
		return false, err
	}
	refs, err := git(ctx, root, nil, "for-each-ref", "--count=1")
	return err == nil && len(refs) == 0, err
}

// stays is why the branch of a connection is left. It is an attach.ErrRefused without its words: the
// forge's side may be gone by the time this is asked again, so "nothing was changed" would not hold.
type stays string

func (s stays) Error() string { return string(s) }

func (stays) Is(target error) bool { return target == attach.ErrRefused }

// Removable refuses, unless the branch of the connection holds commit, Reel made it and nothing has
// moved the branch since, and no checkout stands on that branch.
func Removable(ctx context.Context, root, commit string) error {
	if !fullHash.MatchString(commit) {
		return stays("the commit of the branch " + attach.AttachBranch + " is not named by its full hash. Look at the folder again")
	}
	a := &asking{ctx: ctx, root: root}
	held, made := a.commit(attachRef), a.madeByReel(commit)
	// A commit made again can look like Reel's in all it holds. The branch's history here cannot: making
	// it writes one entry, and any later move, rename or making anew adds or changes one.
	var history string
	if held == commit {
		history = a.text("log", "-g", "--format=%H%x09%gs", attachRef, "--")
	}
	// The main folder's HEAD is asked by itself: the list of checkouts does not know it here.
	head, others := a.text("symbolic-ref", "-q", "HEAD"), a.text("worktree", "list", "--porcelain", "-z")
	switch {
	case a.failed != nil:
		return a.failed
	case held == "":
		return stays("the branch " + attach.AttachBranch + " is not in this folder any more. Look at the folder again")
	case held != commit:
		return stays("the branch " + attach.AttachBranch + " holds another commit than the one Reel made, so it is left. " +
			"Keep it under another name with `git branch -m " + attach.AttachBranch + " reel-attach-kept`, then look again")
	case made && history == "":
		return stays("Reel cannot show that the commit on " + attach.AttachBranch + " is as it made it, since this folder keeps no history of the branch, so the branch is left. " +
			"Where nothing on it is wanted, remove it with `git branch -D " + attach.AttachBranch + "`")
	case !made || history != commit+"\t"+connectSubject && history != commit+"\t"+beginSubject:
		return stays("the commit on " + attach.AttachBranch + " is not as Reel made it, so the branch is left. " +
			"Where nothing on it is wanted, remove it with `git branch -D " + attach.AttachBranch + "`")
	case head == attachRef || slices.Contains(strings.Split(others, "\x00"), "branch "+attachRef):
		return stays("the branch " + attach.AttachBranch + " is checked out. Check out another branch there, then take it back")
	}
	return nil
}

// madeByReel says whether a commit is as Reel makes one: it adds the record to its one parent, its
// whole message is one of the two, and its author and committer are the same in name, address and time.
// git commit-tree writes both at once; an amend or a rebase writes the second anew.
func (a *asking) madeByReel(commit string) bool {
	if a.commit(commit) != commit {
		return false
	}
	head, message, _ := strings.Cut(a.text("cat-file", "commit", commit), "\n\n")
	lines := strings.Split(head, "\n")
	if len(lines) != 4 {
		return false
	}
	parent, one := strings.CutPrefix(lines[1], "parent ")
	author, by := strings.CutPrefix(lines[2], "author ")
	committer, too := strings.CutPrefix(lines[3], "committer ")
	message = strings.TrimSpace(message)
	return one && by && too && author == committer && (message == connectSubject || message == beginSubject) &&
		a.has(commit, attach.RecordPath) && !a.has(parent, attach.RecordPath)
}

// Remove removes the branch of the connection while it holds the commit. One that is gone is done.
func Remove(ctx context.Context, root, commit string) error {
	a := &asking{ctx: ctx, root: root}
	if a.commit(attachRef) == "" {
		return a.failed
	}
	if err := Removable(ctx, root, commit); err != nil {
		return err
	}
	return removeAt(ctx, root, commit)
}

// removeAt deletes the branch on the condition that it still holds the commit: git checks and deletes
// under one lock, so a commit put there since the look is not lost.
func removeAt(ctx context.Context, root, commit string) error {
	_, err := git(ctx, root, nil, "update-ref", "--no-deref", "-d", attachRef, commit)
	return err
}

// asking reads a repository and keeps the first thing git could not answer.
type asking struct {
	ctx    context.Context
	root   string
	failed error
}

// run is the output of a command and whether git said yes: its exit 1 is a no, and no failure.
func (a *asking) run(args ...string) (string, bool) {
	out, err := git(a.ctx, a.root, nil, args...)
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		a.failed = cmp.Or(a.failed, err)
	}
	return string(bytes.TrimSpace(out)), err == nil
}

func (a *asking) text(args ...string) string {
	out, _ := a.run(args...)
	return out
}

// commit is the one a ref holds, "" where there is no such ref.
func (a *asking) commit(ref string) string {
	return a.text("rev-parse", "--verify", "-q", ref+"^{commit}")
}

func (a *asking) ancestor(commit, of string) bool {
	if commit == "" || of == "" {
		return false
	}
	_, yes := a.run("merge-base", "--is-ancestor", commit, of)
	return yes
}

// has says whether a commit holds a path.
func (a *asking) has(commit, path string) bool {
	return commit != "" && a.text("ls-tree", commit, "--", path) != ""
}

// connected says whether a commit has Reel's record and no Jig. Both at once are Jig put back, which
// the plan refuses.
func (a *asking) connected(commit string) bool {
	return a.has(commit, attach.RecordPath) && !a.has(commit, jigformat.ManifestPath)
}

// describesBoard says whether the process file of a commit has a section board, one that cannot be read included.
func (a *asking) describesBoard(commit string) bool {
	_, found, err := Source{}.Board(a.ctx, a.root, commit)
	if err != nil && !errors.Is(err, external.ErrBoard) && !errors.Is(err, process.ErrInvalid) {
		a.failed = cmp.Or(a.failed, err)
	}
	return found || errors.Is(err, external.ErrBoard)
}

// ours reads what reel/attach holds: it is a connection when it adds the record to its one parent.
func (a *asking) ours(b *attach.Branch, commit string) {
	b.State, b.Commit = attach.BranchForeign, commit
	line := strings.Fields(a.text("rev-list", "--parents", "-n", "1", commit))
	if len(line) != 2 || !a.has(commit, attach.RecordPath) || a.has(line[1], attach.RecordPath) {
		return
	}
	b.Parent = line[1]
	b.Bare = !a.has(b.Parent, jigformat.ManifestPath)
	files := a.text("diff-tree", "-r", "-z", "--no-renames", "--name-only", b.Parent, commit)
	b.Files = len(strings.FieldsFunc(files, func(r rune) bool { return r == 0 }))
	if at, err := strconv.ParseInt(a.text("log", "-1", "--format=%ct", commit), 10, 64); err == nil {
		b.Since = time.Unix(at, 0).UTC()
	}
	// Merged and taken back: the branch is in the default one, or a squash of it added the record since.
	back := a.ancestor(commit, b.Tip) || b.Tip != "" &&
		a.text("log", "-1", "--format=%H", "--full-history", "--no-renames", "--diff-filter=A", b.Parent+".."+b.Tip, "--", attach.RecordPath) != ""
	switch {
	case back || !a.ancestor(b.Parent, b.Tip):
		b.State = attach.BranchOld
	case b.Parent == b.Tip:
		b.State = attach.BranchWaits
	default:
		b.State = attach.BranchBehind
	}
}

// shown is the commit the page shows and makes, with the files of the commit a bare one stands on.
type shown struct {
	Move
	tree commitTree
	// board is what the tracker that was chosen adds, and noBoard why it adds nothing.
	board   *attach.AddedBoard
	noBoard error
}

// shownPlan plans the command's commit, or for a folder that never had Jig the one that begins it, with the
// board of the tracker where one was chosen.
func shownPlan(ctx context.Context, root string, with *attach.Tracker) (s shown, err error) {
	if _, err := Head(ctx, root); errors.Is(err, nodes.ErrNotFound) {
		switch empty, err := Empty(ctx, root); {
		case err != nil:
			return s, err
		case empty:
			return s, attach.NoCommit(root)
		}
		return s, notMoved("%s stands on a branch with no commit. Check out a branch that has one, then look again", root)
	}
	if s.Move, s.tree, err = planAttach(ctx, root); errors.Is(err, attach.ErrNoJig) {
		if s.Move, s.tree, err = opened(ctx, root, attach.AttachBranch, beginSubject); err == nil {
			s.Plan, err = attach.Begin(s.tree, s.On)
		}
	}
	if err == nil && with != nil {
		err = s.addBoard(ctx, *with)
	}
	if err != nil {
		return shown{}, err
	}
	// Last, so that it looks at every file the commit has.
	return s, s.unheld(ctx, s.tree)
}

// addBoard adds the section to the process file as the plan leaves it. Its error is git's; a file or a choice
// the section does not fit is said in noBoard, and the plan stays without it.
func (s *shown) addBoard(ctx context.Context, with attach.Tracker) error {
	file, err := Source{}.BoardFile(ctx, s.root, s.Base)
	if err != nil {
		if errors.Is(err, process.ErrInvalid) {
			s.noBoard, err = err, nil
		}
		return err
	}
	added := attach.AddedBoard{Old: file.Content, Had: file.Had}
	if begun, writes := s.Content(process.ProjectPath); writes {
		file.Content, file.Had = begun, true
	}
	if added.New, added.Setup, s.noBoard = (Source{}).WithBoard(file, with.Board); s.noBoard != nil {
		return nil
	}
	plan, pattern, err := s.AddBoard(s.tree, added.New, with.Numbers)
	if s.noBoard = err; err == nil {
		added.Pattern = pattern
		s.Plan, s.board = plan, &added
	}
	return nil
}

// Propose works out the connection of the project and all a person is shown of it. It writes nothing.
func Propose(ctx context.Context, root string, with *attach.Tracker) (attach.Proposal, error) {
	var none attach.Proposal
	m, err := shownPlan(ctx, root, with)
	if err != nil {
		return none, err
	}
	p := attach.Proposal{Plan: m.Plan, Base: m.Base, On: m.On, Branch: m.Branch, Mentions: m.Mentions, Board: m.board, NoBoard: m.noBoard}
	if m.Bare {
		p.Total, p.Was = len(m.tree.files), map[string][]byte{}
		p.Overview = attach.Briefing(m.Blank, m.tree.files)
		for _, c := range m.Preview() {
			if _, held := m.tree.files[c.Path]; !held {
				continue
			}
			if p.Was[c.Path], err = m.tree.Read(c.Path); err != nil {
				return none, err
			}
		}
	} else {
		p.OwnHooks = OwnHooks(root)
		text, err := git(ctx, root, nil, "cat-file", "blob", m.Base+":"+jigformat.ManifestPath)
		if err != nil {
			return none, err
		}
		manifest, err := jigformat.ParseManifest(text)
		if err != nil {
			return none, err
		}
		p.Jig = manifest.Version
	}
	if p.Uncommitted, err = Uncommitted(ctx, root); err != nil {
		return none, err
	}
	p.Unpushed, err = Unpushed(ctx, root, m.On, m.Base)
	return p, err
}

// CommitShown plans again and commits only the plan that was shown, named by its base and digest, with
// the accepted documents in place of the empty forms.
func CommitShown(ctx context.Context, root string, a attach.Answer) (string, error) {
	m, err := shownPlan(ctx, root, a.Tracker)
	if err != nil {
		return "", err
	}
	if m.noBoard != nil || m.Base != a.Base || (attach.Proposal{Plan: m.Plan, Base: m.Base, On: m.On}).Digest() != a.Digest {
		return "", attach.ErrMoved
	}
	if m.Plan, err = m.Fill(a.Knowledge); err != nil {
		return "", err
	}
	return m.Commit(ctx, a.Yes)
}

// Uncommitted counts the files of the folder that no commit holds as they are.
func Uncommitted(ctx context.Context, root string) (int, error) {
	out, err := git(ctx, root, nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=all")
	return bytes.Count(out, []byte{0}), err
}

// Unpushed are the commits up to of that origin's branch on, as last fetched, lacks: none where nothing
// was fetched.
func Unpushed(ctx context.Context, root, on, of string) ([]attach.Commit, error) {
	a := &asking{ctx: ctx, root: root}
	origin := a.commit("refs/remotes/origin/" + on)
	if a.failed != nil || origin == "" {
		return nil, a.failed
	}
	out, err := git(ctx, root, nil, "log", "-z", "--format=%H %s", origin+".."+of, "--")
	if err != nil {
		return nil, err
	}
	var all []attach.Commit
	for line := range strings.SplitSeq(string(out), "\x00") {
		if hash, title, found := strings.Cut(line, " "); found {
			all = append(all, attach.Commit{Hash: hash, Title: title})
		}
	}
	return all, nil
}

// OwnHooks says whether the person's own settings of Claude Code in the folder call Jig's scripts,
// which no commit takes out.
func OwnHooks(root string) bool {
	text, err := os.ReadFile(filepath.Join(root, OwnSettings))
	return err == nil && strings.Contains(string(text), ".ai/scripts/jig")
}

// OwnSettings is where those stand.
const OwnSettings = ".claude/settings.local.json"
