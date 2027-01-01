package claudecode

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/workspace"
)

// lostRun is an attempt that was cut off while its agent worked: the tree holds what the agent left,
// its state directory stays and nothing of it runs.
type lostRun struct {
	*fixtureRun
	// start is the name the attempt gave the tree, before its files, and state its directory.
	start, state string
	before       map[string]string
}

// lose starts an attempt in the real sandbox over a repository of files, changed by prepare as an
// earlier stage would have, runs script as the agent and cuts the attempt off. While it still works,
// during is called with it.
func lose(t *testing.T, files map[string]string, prepare func(tree string), script string, during ...func(*attempt)) *lostRun {
	t.Helper()
	f := scripted(t, script+"\necho > \"$out/ready\"\nsleep 60")
	f.request.Tree, f.request.BaseCommit = repository(t, files)
	if prepare != nil {
		prepare(f.request.Tree)
	}
	l := &lostRun{fixtureRun: f, before: contents(t, f.request.Tree), state: filepath.Join(f.runtime.Data, "state", f.request.Attempt)}
	execution := f.start(t)
	deadline := time.Now().Add(time.Minute)
	for {
		if _, err := os.Stat(filepath.Join(l.state, "out", "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the script did not get to its end")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, d := range during {
		d(execution.(*attempt))
	}
	kept := filepath.Join(realDir(t), "kept")
	if err := os.CopyFS(kept, os.DirFS(l.state)); err != nil {
		t.Fatal(err)
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	result(t, execution)
	if err := errors.Join(os.RemoveAll(l.state), os.Rename(kept, l.state)); err != nil {
		t.Fatal(err)
	}
	for _, e := range observed(execution) {
		if e.Type == "tree" {
			l.start = e.Message
		}
	}
	if l.start == "" {
		t.Fatal("the attempt named no tree")
	}
	return l
}

// contents are the files of a tree but for git's own, each by its kind and what it holds.
func contents(t *testing.T, tree string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(tree, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(tree, path)
		switch {
		case name == ".git":
			return filepath.SkipDir
		case d.IsDir():
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			found[name] = "link " + target
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		kind := "file "
		if info.Mode()&0o100 != 0 {
			kind = "program "
		}
		found[name] = kind + string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (l *lostRun) putBack() error { return l.runtime.PutBack(context.Background(), l.request, l.start) }

// refused asks for a put-back that has to fail and to leave every file as the agent did.
func (l *lostRun) refused(t *testing.T, ctx context.Context) error {
	t.Helper()
	left := contents(t, l.request.Tree)
	err := l.runtime.PutBack(ctx, l.request, l.start)
	if err == nil {
		t.Fatal("the tree was put back")
	}
	if now := contents(t, l.request.Tree); !maps.Equal(now, left) {
		t.Errorf("the files changed: %q, they were %q", now, left)
	}
	return err
}

// object is where the lost attempt keeps the object of a hash, in either of its two folders.
func (l *lostRun) objects(hash string) (found []string) {
	for _, dir := range []string{"start", "git/objects"} {
		path := filepath.Join(l.state, dir, hash[:2], hash[2:])
		if _, err := os.Lstat(path); err == nil {
			found = append(found, path)
		}
	}
	return found
}

// blobOf is the hash git gives content, and replace lays another object under a hash of the lost attempt.
func blobOf(t *testing.T, content string) string {
	t.Helper()
	dir := realDir(t)
	write(t, filepath.Join(dir, "blob"), content)
	return git(t, dir, "hash-object", "blob")
}

func (l *lostRun) replace(t *testing.T, hash, object string) {
	t.Helper()
	paths := l.objects(hash)
	if len(paths) == 0 {
		t.Fatalf("the lost attempt keeps no %s", hash)
	}
	b, err := os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if err := errors.Join(os.Chmod(path, 0o600), os.WriteFile(path, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

var startFiles = map[string]string{
	".gitignore": "vendor/\nlocal.cfg\n", "gone.txt": "gone\n", "plain.sh": "#!/bin/sh\n", "isfile": "a file\n",
	"dir/inner.txt": "inner\n", "edited.txt": "base\n",
}

// An earlier stage left the tree ahead of the base commit: a conflict's marks, new files, a link, a
// program and what git ignores.
const marked = "<<<<<<< ours\nmine\n=======\ntheirs\n>>>>>>> theirs\n"

func earlierWork(t *testing.T) func(string) {
	return func(tree string) {
		write(t, filepath.Join(tree, "edited.txt"), marked)
		write(t, filepath.Join(tree, "added.txt"), "added by an earlier stage\n")
		write(t, filepath.Join(tree, "tool.sh"), "#!/bin/sh\necho tool\n")
		write(t, filepath.Join(tree, "vendor", "pkg", "a.php"), "package\n")
		write(t, filepath.Join(tree, "local.cfg"), "local\n")
		if err := errors.Join(os.Chmod(filepath.Join(tree, "tool.sh"), 0o755), os.Symlink("added.txt", filepath.Join(tree, "link"))); err != nil {
			t.Fatal(err)
		}
	}
}

const agentWork = `
rm added.txt gone.txt isfile link
mkdir isfile && echo x > isfile/x
rm -r dir && echo now-a-file > dir
chmod -x tool.sh
chmod +x plain.sh
mkdir -p new/deep && echo new > new/deep/f
ln -s edited.txt link
echo agent > edited.txt`

// Taking the finished change names the tree anew, and a cut right after it must not have lost the
// start.
func TestPutBackGivesTheStartBack(t *testing.T) {
	t.Parallel()
	l := lose(t, startFiles, earlierWork(t), agentWork, func(a *attempt) {
		if _, _, err := a.snapshot(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
	index, err := os.ReadFile(filepath.Join(l.request.Tree, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.putBack(); err != nil {
		t.Fatal(err)
	}
	if now := contents(t, l.request.Tree); !maps.Equal(now, l.before) {
		t.Errorf("the tree is %q, it was %q", now, l.before)
	}
	if hash, err := l.runtime.TreeHash(context.Background(), l.request); err != nil || hash != l.start {
		t.Errorf("%q %v, the start is %q", hash, err, l.start)
	}
	if after, _ := os.ReadFile(filepath.Join(l.request.Tree, ".git", "index")); !slices.Equal(after, index) {
		t.Error("the index of the tree was written")
	}
	// Doing it again finds nothing to do, and nothing of the look stays.
	if err := l.putBack(); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(l.state + besideState); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the directory of the look stayed: %v", err)
	}
	if err := l.runtime.Discard(context.Background(), l.request.Attempt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(l.state); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the state directory stayed: %v", err)
	}
}

// Git adds nothing that is ignored, so with other rules a put-back would delete what was ignored
// before, and the name of the tree would not tell.
func TestPutBackLeavesTheTreeWhenTheRulesOfIgnoringDiffer(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"emptied":        ": > .gitignore\necho agent > edited.txt",
		"a nested one":   "mkdir new && echo x > new/.gitignore && echo x > new/x\necho agent > edited.txt",
		"another case":   "rm .gitignore && printf 'x\\n' > .GitIgnore\necho agent > edited.txt",
		"the attributes": "echo '*.txt text' > .gitattributes\nprintf 'agent\\r\\n' > edited.txt",
		"a repository":   "git init -q sub && cd sub && echo a > a && git add a && git -c user.name=a -c user.email=a@example.invalid commit -q -m a && cd ..",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := lose(t, startFiles, earlierWork(t), script)
			err := l.refused(t, context.Background())
			want := ".gitignore"
			switch name {
			case "a repository":
				want = "repository"
			case "the attributes":
				want = ".gitattributes differs"
			}
			if !strings.Contains(strings.ToLower(err.Error()), want) {
				t.Errorf("%v", err)
			}
		})
	}
}

// Git writes over what stands where a file or a folder of the start goes, and what it ignores or
// passes over is in no record.
func TestPutBackLeavesAFileNoRecordHolds(t *testing.T) {
	t.Parallel()
	// sub is ignored as a file and not as a folder.
	files := maps.Clone(startFiles)
	files[".gitignore"] += "sub\n!sub/\n"
	files["sub/kept.txt"] = "kept\n"
	files["straße"] = "street\n"
	earlier := func(tree string) {
		earlierWork(t)(tree)
		write(t, filepath.Join(tree, "more", "new.txt"), "new\n")
	}
	for name, c := range map[string]struct{ script, unrecorded, holds string }{
		"in a folder where a file goes": {"rm isfile && mkdir isfile && mv local.cfg isfile/", "isfile/local.cfg", "local\n"},
		"an ignored folder there":       {"rm isfile && mkdir -p isfile/vendor && echo mine > isfile/vendor/v", "isfile/vendor/v", "mine\n"},
		"where a folder goes":           {"rm -r sub && mv local.cfg sub", "sub", "local\n"},
		// The folder hides itself, so the file of the start is in neither tree's rules nor in the records.
		"at the path of a file": {"printf '*\\n' > more/.gitignore && echo mine > more/new.txt", "more/new.txt", "mine\n"},
		"in another case":       {"rm isfile && mkdir ISFILE && mv local.cfg ISFILE/", "ISFILE/local.cfg", "local\n"},
		// Git passes over a .git that is no repository.
		"in a .git": {"rm isfile && mkdir -p isfile/.git && echo mine > isfile/.git/v", "isfile/.git/v", "mine\n"},
		// One name to the disk, two to anything that only compares small letters.
		"under a name only the disk takes for the same": {"rm 'straße' && mkdir STRASSE && mv local.cfg STRASSE/", "STRASSE/local.cfg", "local\n"},
		"a link where a folder goes":                    {"rm -r sub && ln -s local.cfg sub", "sub", "local\n"},
		"deeper in a folder that is not ignored":        {"rm isfile && mkdir -p isfile/b && echo a > isfile/b/a && mv local.cfg isfile/b/", "isfile/b/local.cfg", "local\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := lose(t, files, earlier, c.script+"\necho agent > edited.txt")
			err := l.refused(t, context.Background())
			if !strings.Contains(err.Error(), "no record") {
				t.Errorf("%v", err)
			}
			if b, err := os.ReadFile(filepath.Join(l.request.Tree, c.unrecorded)); string(b) != c.holds {
				t.Errorf("%s holds %q %v", c.unrecorded, b, err)
			}
		})
	}
}

// Git cleans what it adds by the attributes, so the kept change need not hold the bytes on the disk,
// and a put-back would write over them.
func TestPutBackLeavesBytesTheKeptChangeDoesNotHold(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, holds, attributes, script, why string
	}{
		"CRLF in a text file":           {"edited.txt", "base\n", "*.txt text\n", "printf 'agent\\r\\n' > edited.txt", "byte for byte"},
		"a binary the agent calls text": {"data.bin", "a\x00b\r\n", "", "printf '*.bin text\\n' > .gitattributes && printf 'x\\r\\ny\\r\\n' > data.bin", ".gitattributes differs"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := maps.Clone(startFiles)
			files[c.file] = c.holds
			if c.attributes != "" {
				files[".gitattributes"] = c.attributes
			}
			l := lose(t, files, func(string) {}, c.script)
			if err := l.refused(t, context.Background()); !strings.Contains(err.Error(), c.why) {
				t.Errorf("%v", err)
			}
		})
	}
}

// The rules of ignoring are those the attempt found, whatever the base commit has.
func TestPutBackKeepsWhatAnEarlierStageBeganToIgnore(t *testing.T) {
	t.Parallel()
	l := lose(t, startFiles, func(tree string) {
		write(t, filepath.Join(tree, ".gitignore"), startFiles[".gitignore"]+"later/\n")
		write(t, filepath.Join(tree, "later", "x"), "ignored since\n")
	}, "echo agent > edited.txt")
	if err := l.putBack(); err != nil {
		t.Fatal(err)
	}
	if now := contents(t, l.request.Tree); !maps.Equal(now, l.before) {
		t.Errorf("the tree is %q, it was %q", now, l.before)
	}
}

// A node may take away a package's file of a sealed name and can make none: the put-back makes it again.
func TestPutBackMakesAPackagesSealedFile(t *testing.T) {
	t.Parallel()
	l := lose(t, map[string]string{"vendor/p/.claude/settings.local.json": "{}\n"}, nil, "rm -r vendor/p")
	if err := l.putBack(); err != nil {
		t.Fatal(err)
	}
	if now := contents(t, l.request.Tree); !maps.Equal(now, l.before) {
		t.Errorf("the tree is %q, it was %q", now, l.before)
	}
}

// What a lost agent made in place of the person's folders goes as any file does, a link too.
func TestPutBackTakesAwayTheFoldersOfALostAgent(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"folders":                     "mkdir .claude .husky && echo x > .claude/settings.json && echo x > .husky/pre-commit",
		"a folder in place of a link": "rm .linked/.husky && mkdir .linked/.husky && echo x > .linked/.husky/pre-commit",
		"links":                       "mkdir .agents && echo x > .agents/a && ln -s .agents .claude && ln -s .agents .husky",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := lose(t, map[string]string{"a.txt": "a\n", ".linked/hooks/pre-commit": "true\n"}, func(tree string) {
				if err := os.Symlink("hooks", filepath.Join(tree, ".linked", ".husky")); err != nil {
					t.Fatal(err)
				}
			}, script)
			if err := l.putBack(); err != nil {
				t.Fatal(err)
			}
			if now := contents(t, l.request.Tree); !maps.Equal(now, l.before) {
				t.Errorf("the tree is %q, it was %q", now, l.before)
			}
			for _, dir := range []string{".claude", ".husky", ".agents"} {
				if _, err := os.Lstat(filepath.Join(l.request.Tree, dir)); err == nil {
					t.Errorf("%s stayed", dir)
				}
			}
		})
	}
}

// A content that is not there is found before the first file is written.
func TestPutBackAsksForEveryContentFirst(t *testing.T) {
	t.Parallel()
	l := lose(t, startFiles, earlierWork(t), agentWork)
	// The start of edited.txt comes after other files in git's order.
	paths := l.objects(blobOf(t, marked))
	if len(paths) == 0 {
		t.Fatal("the lost attempt keeps no start of edited.txt")
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	l.refused(t, context.Background())
}

// The agent could write in its state directory: only the name of the tree, counted from the files,
// says that the start is back.
func TestPutBackDoesNotBelieveTheStateDirectory(t *testing.T) {
	t.Parallel()
	t.Run("another content", func(t *testing.T) {
		t.Parallel()
		l := lose(t, startFiles, earlierWork(t), agentWork)
		other := realDir(t)
		git(t, other, "init", "-q")
		write(t, filepath.Join(other, "f"), "planted\n")
		hash := git(t, other, "hash-object", "-w", "f")
		l.replace(t, blobOf(t, marked), filepath.Join(other, ".git", "objects", hash[:2], hash[2:]))
		l.refused(t, context.Background())
	})
	// Another list under the name of the start: git keeps that name for the tree it read, so the check
	// must not take it from there. A stop of the daemon meanwhile does not cut off the way back.
	t.Run("another list of files", func(t *testing.T) {
		t.Parallel()
		l := lose(t, startFiles, earlierWork(t), agentWork)
		base := git(t, l.request.Tree, "rev-parse", "HEAD^{tree}")
		l.replace(t, l.start, filepath.Join(l.request.Tree, ".git", "objects", base[:2], base[2:]))
		l.refused(t, context.Background())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		l.runtime.Sandbox = &cancelling{Sandbox: l.runtime.Sandbox, at: "read-tree", cancel: cancel}
		l.refused(t, ctx)
	})
	t.Run("a link out", func(t *testing.T) {
		t.Parallel()
		l := lose(t, startFiles, earlierWork(t), agentWork)
		outside := filepath.Join(realDir(t), "objects")
		start := filepath.Join(l.state, "start")
		if err := errors.Join(os.Rename(start, outside), os.Symlink(outside, start), os.RemoveAll(filepath.Join(l.state, "git", "objects"))); err != nil {
			t.Fatal(err)
		}
		l.refused(t, context.Background())
	})
}

// cancelling ends a context as git gets to one of its steps.
type cancelling struct {
	workspace.Sandbox
	at     string
	cancel context.CancelFunc
}

func (c *cancelling) Run(ctx context.Context, limits workspace.Limits, command workspace.Command) ([]byte, error) {
	if slices.Contains(command.Args, c.at) {
		c.cancel()
	}
	return c.Sandbox.Run(ctx, limits, command)
}

// A stop of the daemon before the first file leaves the tree, and one after it does not leave half.
func TestPutBackWhileReelStops(t *testing.T) {
	t.Parallel()
	t.Run("before the files", func(t *testing.T) {
		t.Parallel()
		l := lose(t, startFiles, earlierWork(t), agentWork)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		l.runtime.Sandbox = &cancelling{Sandbox: l.runtime.Sandbox, at: "--numstat", cancel: cancel}
		if err := l.refused(t, ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	})
	t.Run("at the files", func(t *testing.T) {
		t.Parallel()
		l := lose(t, startFiles, earlierWork(t), agentWork)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		l.runtime.Sandbox = &cancelling{Sandbox: l.runtime.Sandbox, at: "--reset", cancel: cancel}
		if err := l.runtime.PutBack(ctx, l.request, l.start); err != nil {
			t.Fatal(err)
		}
		if now := contents(t, l.request.Tree); !maps.Equal(now, l.before) {
			t.Errorf("the tree is %q, it was %q", now, l.before)
		}
	})
}

// What the lost attempt left is the start of the next one: its hash is asked in full.
func TestPutBackAsksForAWholeHash(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, artifacts.Change)
	for _, hash := range []string{"", "HEAD", "abc123", "--help"} {
		if err := f.runtime.PutBack(context.Background(), f.request, hash); err == nil || !strings.Contains(err.Error(), "hash") {
			t.Errorf("%q: %v", hash, err)
		}
	}
}
