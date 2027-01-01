package claudecode

import (
	"cmp"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// besideState is added to an attempt's state directory for the one a later look at its tree uses:
// what the lost attempt left in its own is not touched by it, and read by a put-back alone.
const besideState = ".tree"

// startObjects is where an attempt without checks keeps what git wrote as it named its tree before
// the agent started. Every later look makes git's folder anew.
const startObjects = "start"

// TreeHash names the tree of a request as it stands, the way an attempt names it before it starts.
func (r *Runtime) TreeHash(ctx context.Context, req executors.Request) (hash string, err error) {
	err = r.looking(ctx, req, func(a *attempt) (err error) {
		hash, _, err = a.snapshot(ctx)
		return err
	})
	if err != nil {
		return "", err
	}
	return hash, nil
}

// TreeFiles lists what differs in the tree of a request from its base commit.
func (r *Runtime) TreeFiles(ctx context.Context, req executors.Request) (listing executors.Listing, err error) {
	err = r.looking(ctx, req, func(a *attempt) error {
		tree, git, err := a.snapshot(ctx)
		if err != nil {
			return err
		}
		raw, err := git("diff-tree", "-r", "-z", "--no-renames", "--no-abbrev", req.BaseCommit, tree)
		if err != nil {
			return fmt.Errorf("git cannot compare the trees: %w", err)
		}
		listing = executors.Listing{Tree: tree, Files: map[string]string{}}
		fields := strings.Split(string(raw), "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			entry := strings.Fields(strings.TrimPrefix(fields[i], ":"))
			if len(entry) != 5 {
				return errors.New("git listed the change in a form of its own")
			}
			listing.Files[fields[i+1]] = entry[1] + " " + entry[3]
		}
		return nil
	})
	if err != nil {
		return executors.Listing{}, err
	}
	return listing, nil
}

// Unfinished gives the patch from the base commit to a tree as it stands, for a conversation about a
// stage that is at work or was stopped. It is taken as a change is, so what git ignores is not in
// it, and nothing of the tree or its .git is written.
func (r *Runtime) Unfinished(ctx context.Context, req executors.Request) (patch []byte, err error) {
	err = r.looking(ctx, req, func(a *attempt) error {
		_, taken, refusal := a.patch(ctx)
		if refusal != nil {
			return errors.New(refusal.Failure.Message)
		}
		if named := artifacts.NameSecrets(taken); named != "" {
			return fmt.Errorf("the unfinished change %s: %s", artifacts.HoldsSecret, named)
		}
		patch = taken
		return nil
	})
	if err != nil {
		return nil, err
	}
	return patch, nil
}

// PutBack puts the tree of a lost attempt back to the one of hash, the name the attempt gave it
// before it started, or leaves it as it is. It writes no file when it is sure to fail: a rule of
// ignoring or an attribute differs, since git would remove what was ignored before or change bytes, and
// the name would not tell, or a content cannot be read. Nor when a file that no record holds, or one under another name, stands
// where a file or a folder of that tree goes: git writes over it. Nor when a file to be changed or
// removed is not byte for byte what git holds of it. Once it writes, a stop of ctx does not cut it
// off. The tree's .git is not written.
//
// The contents that are in no commit lie in the state directory of the lost attempt, which its agent
// could write. Git reads it in the sandbox, and only the name counted from the files is believed.
func (r *Runtime) PutBack(ctx context.Context, req executors.Request, hash string) error {
	if !commitHash.MatchString(hash) {
		return misconfigured("%q is no full hash of a tree", hash)
	}
	return r.looking(ctx, req, func(a *attempt) error {
		lost := filepath.Join(filepath.Dir(a.limits.State), req.Attempt)
		if info, err := os.Lstat(lost); err == nil && info.IsDir() {
			a.limits.Read = append(a.limits.Read, lost)
			a.alternates = []string{filepath.Join(lost, startObjects), filepath.Join(lost, "git", "objects")}
		}
		return a.putBack(ctx, hash)
	})
}

func (a *attempt) putBack(ctx context.Context, hash string) error {
	now, git, err := a.snapshot(ctx)
	if err != nil || now == hash {
		return cmp.Or(ctx.Err(), err)
	}
	raw, err := git("diff-tree", "-r", "-z", "--no-renames", "--no-abbrev", now, hash)
	if err != nil {
		return cmp.Or(ctx.Err(), fmt.Errorf("git cannot compare the trees: %w", err))
	}
	var differ, written []string
	// had are the differing files of the tree as it is, by the name git gives their content.
	had := map[string]held{}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		entry, name := strings.Fields(strings.TrimPrefix(fields[i], ":")), fields[i+1]
		switch {
		case len(entry) != 5:
			return errors.New("git listed the change in a form of its own")
		// Any letters: the disk of a Mac as a rule takes them for the same file.
		case strings.EqualFold(path.Base(name), ".gitignore"):
			return fmt.Errorf("%s differs from the start, so what is ignored may differ", name)
		// A file whose cleaned content is that of the start is in no list of what differs.
		case strings.EqualFold(path.Base(name), ".gitattributes"):
			return fmt.Errorf("%s differs from the start, so what git makes of the bytes may differ", name)
		case entry[0] == "160000" || entry[1] == "160000":
			return fmt.Errorf("%s is a repository inside the repository", name)
		}
		differ = append(differ, name)
		if entry[0] != "000000" {
			had[name] = held{link: entry[0] == "120000", blob: entry[2]}
		}
		if entry[1] != "000000" {
			written = append(written, name)
		}
	}
	if err := unrecorded(git, a.limits.Tree, written); err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	if err := byteForByte(a.limits.Tree, had); err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	// Git stops half way at a content it cannot read, so both sides of every file are read first.
	_, err = git("diff-tree", "-r", "--numstat", "--text", "--no-renames", "--no-ext-diff", "--no-textconv", now, hash)
	if err != nil || ctx.Err() != nil {
		return cmp.Or(ctx.Err(), fmt.Errorf("git cannot read what the files held: %w", err))
	}
	program, err := gitProgram(ctx)
	if err != nil {
		return err
	}
	if err := a.restore(ctx, program, hash, differ); err != nil {
		if back := a.restore(ctx, program, now, differ); back != nil {
			return errors.Join(err, fmt.Errorf("the files could not be returned to how they were: %w", back))
		}
		return err
	}
	return nil
}

// unrecorded refuses where something that no record holds stands at a path that is to be written,
// below it or above it: git writes over such a thing. The disk is asked, not git, which is silent on
// some of what lies there, and the disk says by its own rules which names are one. What the index of
// git, the tree as it is now, does not hold byte for byte is taken for unrecorded, so a name that
// changed by its letters alone refuses as well.
func unrecorded(git gitRun, tree string, written []string) error {
	raw, err := git("ls-files", "-z", "--cached")
	if err != nil {
		return fmt.Errorf("git cannot list the files: %w", err)
	}
	held := map[string]bool{}
	for _, name := range strings.Split(string(raw), "\x00") {
		held[name] = true
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer root.Close()
	only := func(name string) error {
		if held[name] {
			return nil
		}
		return fmt.Errorf("%s is in no record, or its name differs, and stands where a file of the start goes", name)
	}
	check := func(name string) error {
		for i := range len(name) {
			if name[i] != '/' {
				continue
			}
			info, err := root.Lstat(name[:i])
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil
			case err != nil:
				return err
			case !info.IsDir():
				return only(name[:i])
			}
		}
		info, err := root.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case !info.IsDir():
			return only(name)
		}
		return fs.WalkDir(root.FS(), name, func(below string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			return only(below)
		})
	}
	for _, name := range written {
		if err := check(name); err != nil {
			return err
		}
	}
	return nil
}

// held is a file as a tree of git holds it.
type held struct {
	link bool
	blob string
}

// byteForByte refuses where a file on the disk is not the content git holds of it. Git cleans what it
// adds by the attributes, as of line ends, so the kept change may lack bytes that only the disk has.
func byteForByte(tree string, files map[string]held) error {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, file := range files {
		blob, err := blobName(root, name, file)
		if err != nil || blob != file.blob {
			return errors.Join(fmt.Errorf("%s: the kept change does not hold it byte for byte", name), err)
		}
	}
	return nil
}

// blobName is the name git gives the bytes on the disk as they are. No link is followed.
func blobName(root *os.Root, name string, file held) (string, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return "", err
	}
	var sum hash.Hash = sha1.New()
	if len(file.blob) == 2*sha256.Size {
		sum = sha256.New()
	}
	if file.link {
		target, err := root.Readlink(name)
		fmt.Fprintf(sum, "blob %d\x00%s", len(target), target)
		return hex.EncodeToString(sum.Sum(nil)), err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("it is no file")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fmt.Fprintf(sum, "blob %d\x00", info.Size())
	_, err = io.Copy(sum, f)
	return hex.EncodeToString(sum.Sum(nil)), err
}

// restore writes the files of a tree and asks of the disk whether they are that tree. Half a put-back
// is worse than either end, so it has a minute of its own, whatever ctx says.
func (a *attempt) restore(ctx context.Context, program, tree string, differ []string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	git := a.git(ctx, program)
	// Git leaves a file alone when the index holds what is asked for, so the index says what is on the disk.
	if _, err := a.nameAnew(git); err != nil {
		return err
	}
	// Reel's own writing: a package's file of a sealed name that an attempt took away is made again, and a
	// folder it made goes, though a place of the person's is in it by now.
	limits := a.limits
	limits.Frozen, limits.Sealed = notForNodes, nil
	if _, err := a.gitIn(ctx, program, limits)("read-tree", "--reset", "-u", tree); err != nil {
		return fmt.Errorf("git cannot write the files: %w", err)
	}
	if err := syncFiles(a.limits.Tree, differ); err != nil {
		return fmt.Errorf("the files are not on the disk yet: %w", err)
	}
	// A folder may be a link again by now, through which no place may be named.
	a.limits.Frozen = frozen(a.limits.Tree)
	got, err := a.nameAnew(a.git(ctx, program))
	if err == nil && got != tree {
		err = errors.New("the files written are not the ones asked for")
	}
	return err
}

// nameAnew names the tree as it is on the disk, as a snapshot does, and keeps the objects the snapshot
// wrote. The index is made anew: one that read a tree gives that tree's name back for it, whatever the
// objects it read hold.
func (a *attempt) nameAnew(git gitRun) (string, error) {
	for _, name := range []string{"git/index", "git/index.lock"} {
		if err := a.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if err := a.copyIndex(); err != nil {
		return "", err
	}
	if _, err := git("add", "-A"); err != nil {
		return "", fmt.Errorf("%w: %w", errTree, err)
	}
	out, err := git("write-tree")
	if err != nil {
		return "", fmt.Errorf("%w: %w", errTree, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// syncFiles brings the named files of a tree and the folders above them to the disk itself, so that a
// second power cut leaves the start of the next attempt whole. No link is followed.
func syncFiles(tree string, names []string) error {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer root.Close()
	done := map[string]bool{}
	for _, name := range names {
		for ; !done[name]; name = path.Dir(name) {
			done[name] = true
			info, err := root.Lstat(name)
			// One that was removed, or lies below what is a file now.
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				continue
			} else if err != nil {
				return err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				continue
			}
			file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
			if err != nil {
				return err
			}
			if err := errors.Join(file.Sync(), file.Close()); err != nil {
				return err
			}
		}
	}
	return nil
}

// looking reads the tree of a request in a state directory of its own. Git runs what the tree tells
// it to, so it runs in the sandbox, under the mark the request names, and every process is stopped
// before what was read is believed.
func (r *Runtime) looking(ctx context.Context, req executors.Request, read func(*attempt) error) (err error) {
	switch {
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return misconfigured("the runtime has no sandbox or no data directory")
	case !plainID.MatchString(req.Attempt):
		return misconfigured("the attempt has no plain id")
	case !filepath.IsAbs(req.Tree) || !commitHash.MatchString(req.BaseCommit):
		return misconfigured("the request names no tree or no base commit")
	}
	program, home, err := r.locate()
	if err != nil {
		return err
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return misconfigured("the sandbox does not work here: %w", err)
	}
	data, err := r.stateDir()
	if err != nil {
		return err
	}
	tree, err := filepath.EvalSymlinks(req.Tree)
	if err != nil {
		return err
	}
	state := filepath.Join(data, req.Attempt+besideState)
	// One that a crash in the middle of an earlier look left.
	if err := removeState(state); err != nil {
		return err
	}
	if err := os.Mkdir(state, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return errors.Join(err, removeState(state))
	}
	a := &attempt{
		runtime: r, request: req, program: program, home: home, root: root,
		limits: r.limits(req.Attempt, program, home, tree, state), events: make(chan executors.Event, 1),
	}
	defer func() {
		if stopErr := a.stop(); stopErr != nil {
			_ = a.root.Close()
			err = errors.Join(err, stopErr)
			return
		}
		a.clean()
	}()
	if err := a.root.Mkdir("tmp", 0o700); err != nil {
		return err
	}
	return read(a)
}

// Discard removes what a lost attempt left outside its tree; its stream stays. Nothing of the
// attempt may still run.
func (r *Runtime) Discard(_ context.Context, attempt string) error {
	if !plainID.MatchString(attempt) {
		return fmt.Errorf("claudecode: %q is not the id of an attempt", attempt)
	}
	data, err := filepath.EvalSymlinks(r.Data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	state := filepath.Join(data, "state", attempt)
	return errors.Join(removeState(state), removeState(state+besideState))
}

// stateDir is where the state directories lie, by its real path, which is all the sandbox knows.
func (r *Runtime) stateDir() (string, error) {
	dir := filepath.Join(r.Data, "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}
