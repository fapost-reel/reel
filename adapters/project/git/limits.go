package git

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/internal/foldergit"
)

const (
	// longHistory is from how many bytes on a person is told what the history of a project takes.
	longHistory = 2 << 30
	// countWithin bounds the count of a long history, which goes through every object.
	countWithin = 8 * time.Second
)

// FactsOf reads from the git of a folder what Reel does not carry of the commit, with the profiles as the plan, when
// there is one, leaves them. What was read before an error is given beside it.
func FactsOf(ctx context.Context, root, commit string, plan *attach.Plan) (attach.Facts, error) {
	return factsOf(ctx, root, commit, plan, longHistory, countWithin)
}

func factsOf(ctx context.Context, root, commit string, plan *attach.Plan, long int64, within time.Duration) (attach.Facts, error) {
	// What goes through every object comes last: where its time runs out the rest is known. A clone that lacks objects may
	// fail at the rest, so it is asked for after that too.
	f, err := heldBy(ctx, root, commit, plan)
	lacks, failed := lacking(ctx, root, commit)
	f.Lacking = lacks
	// A history with a part missing cannot be counted, and what is missing is said already.
	if err = cmp.Or(err, failed); err != nil || lacks {
		return f, err
	}
	f.History, f.AtMost, err = history(ctx, root, commit, long, within)
	return f, err
}

// heldBy are the facts that the files of the commit show.
func heldBy(ctx context.Context, root, commit string, plan *attach.Plan) (f attach.Facts, err error) {
	entries, err := list(ctx, root, "-r", commit)
	if err != nil {
		return f, err
	}
	for _, e := range entries {
		if e.mode == "160000" {
			f.Modules = append(f.Modules, e.path)
		}
	}
	if f.Large, err = large(ctx, root, entries); err != nil {
		return f, err
	}
	f.Unchecked, f.Unrun, f.Broken, err = unrun(ctx, root, commit, plan)
	return f, err
}

// lacking says whether the folder is a partial clone without an object the commit's history names. Git marks the packs
// of such a clone; its setting is not read here (internal/foldergit).
func lacking(ctx context.Context, root, commit string) (bool, error) {
	at, err := foldergit.Find(root)
	if err != nil {
		return false, err
	}
	packs, err := os.ReadDir(filepath.Join(at.Common, "objects", "pack"))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if !slices.ContainsFunc(packs, func(e os.DirEntry) bool { return strings.HasSuffix(e.Name(), ".promisor") }) {
		return false, nil
	}
	out, err := git(ctx, root, nil, "rev-list", "--objects", "--quiet", "--missing=print", commit)
	return bytes.HasPrefix(out, []byte("?")), err
}

// A file that Git LFS keeps elsewhere is a pointer in the commit: a text that begins so and is shorter than this.
const (
	pointerBegins = "version https://git-lfs.github.com/spec/"
	pointerLimit  = 1024
)

// large are the files of the commit that are pointers of Git LFS. An attribute alone says nothing: a file may have been
// committed whole before it.
func large(ctx context.Context, root string, entries []entry) ([]string, error) {
	files := slices.DeleteFunc(slices.Clone(entries), func(e entry) bool { return !e.regular() })
	if len(files) == 0 {
		return nil, nil
	}
	var objects bytes.Buffer
	for _, e := range files {
		objects.WriteString(e.object + "\n")
	}
	sizes, err := git(ctx, root, &objects, "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, err
	}
	var short []entry
	i := 0
	for line := range strings.Lines(string(sizes)) {
		// An object that is not in this clone has no size.
		if size, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && size < pointerLimit {
			short = append(short, files[i])
		}
		i++
	}
	contents, err := read(ctx, root, short)
	if err != nil {
		return nil, err
	}
	var all []string
	for _, e := range short {
		if bytes.HasPrefix(contents[e.path], []byte(pointerBegins)) {
			all = append(all, e.path)
		}
	}
	return all, nil
}

// unrun says whether the project names no profile with checks, which of them Reel does not run and which end a run, all
// as the plan leaves them.
func unrun(ctx context.Context, root, commit string, plan *attach.Plan) (none bool, out, broken []string, err error) {
	team, err := Source{}.Team(ctx, root, commit)
	if err != nil {
		return false, nil, nil, err
	}
	files, err := Source{}.profiles(ctx, root, commit, nil, nil)
	if err != nil {
		return false, nil, nil, err
	}
	if plan != nil {
		for _, c := range plan.Preview() {
			switch {
			case c.Mode == "":
			case c.Path == settings.TeamFile:
				if team, err = settings.ParseTeam(c.Content); err != nil {
					return false, nil, nil, err
				}
			case strings.HasPrefix(c.Path, ".ai/profiles/"):
				files.entries = append(files.entries, entry{mode: c.Mode, path: c.Path})
				files.contents[c.Path] = c.Content
			}
		}
	}
	none = !slices.ContainsFunc(team.Profiles, func(name string) bool { return name != "generic" })
	out, broken, err = verify.Unrun(team.Profiles, files)
	return none, out, broken, err
}

// history is what the objects of the commit and of all before it take, 0 below long. Only a repository that is as large
// is asked for it. Where the count does not end within its time, atMost says that it is the size of the whole repository.
func history(ctx context.Context, root, commit string, long int64, within time.Duration) (size int64, atMost bool, err error) {
	out, err := git(ctx, root, nil, "count-objects", "-v")
	if err != nil {
		return 0, false, err
	}
	var whole int64
	for line := range strings.Lines(string(out)) {
		if key, value, _ := strings.Cut(strings.TrimSpace(line), ": "); key == "size" || key == "size-pack" {
			kib, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return 0, false, fmt.Errorf("git count-objects in %s: %w", root, err)
			}
			whole += kib << 10
		}
	}
	if whole < long {
		return 0, false, nil
	}
	counting, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	if out, err = git(counting, root, nil, "rev-list", "--objects", "--disk-usage", commit); err != nil {
		if counting.Err() != nil {
			return whole, true, nil
		}
		return 0, false, err
	}
	size, err = strconv.ParseInt(string(bytes.TrimSpace(out)), 10, 64)
	if err != nil || size < long {
		return 0, false, err
	}
	return size, false, nil
}
