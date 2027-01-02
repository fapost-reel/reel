package git

import (
	"context"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/attach"
)

const lfs = "*.bin filter=lfs diff=lfs merge=lfs -text\n"

// noise is a content git cannot make smaller.
func noise(size int) string {
	b := make([]byte, size)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return string(b)
}

// Only what the commit holds is told, whatever stands in the folder or on another branch.
func TestWhatReelDoesNotCarryIsReadFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx, long := context.Background(), int64(300<<10)
	r, plain := newRepo(t, map[string]string{"a.bin": "a\n", ".gitattributes": "* text=auto\n", ".ai/config.yaml": "profiles: [go]\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n"})
	r.git("switch", "-q", "-c", "heavy")
	r.write("heavy.dat", noise(1<<20))
	heavy := r.commit()
	r.git("switch", "-q", "main")
	r.write(".gitattributes", lfs)
	got, err := factsOf(ctx, r.root, plain, nil, long, countWithin)
	if want := (attach.Facts{}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("an ordinary project: %+v, %v", got, err)
	}
	if got, err := factsOf(ctx, r.root, heavy, nil, long, countWithin); err != nil || got.History < 1<<20 || got.History > 2<<20 || got.AtMost {
		t.Errorf("a long history: %+v, %v", got, err)
	}
	// One that is not counted in time is told by the whole repository.
	if got, err := factsOf(ctx, r.root, plain, nil, long, 0); err != nil || got.History < 1<<20 || !got.AtMost {
		t.Errorf("an uncounted history: %+v, %v", got, err)
	}

	r.write(".gitattributes", "* text=auto\n")
	r.write("assets/.gitattributes", lfs)
	// One is what LFS leaves in a commit, the other was committed whole.
	r.write("assets/one\ntwo.bin", "version https://git-lfs.github.com/spec/v1\noid sha256:"+strings.Repeat("a", 64)+"\nsize 2048\n")
	r.write("assets/whole.bin", "x\n")
	r.git("add", "-A")
	r.git("update-index", "--add", "--cacheinfo", "160000,"+plain+",vendor/lib")
	r.git("commit", "-q", "-m", "parts")
	got, err = factsOf(ctx, r.root, r.git("rev-parse", "HEAD"), nil, long, countWithin)
	if want := (attach.Facts{Modules: []string{"vendor/lib"}, Large: []string{"assets/one\ntwo.bin"}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("with both: %+v, %v", got, err)
	}
}

// A partial clone is one that lacks something: a filter that left nothing out is no limit.
func TestAPartialCloneIsOneThatLacksAnObject(t *testing.T) {
	t.Parallel()
	r, _ := newRepo(t, map[string]string{"a.txt": "one\n"})
	r.write("a.txt", "two\n")
	commit := r.commit()
	r.git("config", "uploadpack.allowFilter", "true")
	for filter, lacks := range map[string]bool{"blob:none": true, "blob:limit=1g": false} {
		to := filepath.Join(t.TempDir(), "clone")
		r.git("clone", "-q", "--filter="+filter, "file://"+r.root, to)
		// However small, its history is asked for: one with a part missing cannot be counted, and that is no second row.
		got, err := factsOf(context.Background(), to, commit, nil, 1, countWithin)
		if err != nil || got.Lacking != lacks || lacks != (got.History == 0) {
			t.Errorf("%s: %+v, %v", filter, got, err)
		}
		if packs, _ := filepath.Glob(filepath.Join(to, ".git", "objects", "pack", "*.promisor")); len(packs) == 0 {
			t.Errorf("%s is no partial clone", filter)
		}
	}
	// Where even the list of files is missing, that is still told beside the error.
	to := filepath.Join(t.TempDir(), "clone")
	r.git("clone", "-q", "--filter=tree:0", "--no-checkout", "file://"+r.root, to)
	if got, err := FactsOf(context.Background(), to, commit, nil); err == nil || !got.Lacking {
		t.Errorf("with no trees: %+v, %v", got, err)
	}
}

// The profiles are judged as a run would, and as the plan of a folder without Jig leaves them.
func TestAProfileReelDoesNotRunIsNamed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		files     map[string]string
		unchecked bool
		unrun     []string
		broken    []string
		maps      []string
	}{
		"none": {unchecked: true, files: map[string]string{"a": "a"}},
		"generic alone": {unchecked: true, files: map[string]string{
			".ai/config.yaml": "profiles: [generic]\n", ".ai/profiles/generic/verify.sh": "exit 0\n"}},
		"one Reel does not know, with a script": {files: map[string]string{
			".ai/config.yaml": "profiles: [own]\n", ".ai/profiles/own/profile.yaml": "checks: [tests]\n", ".ai/profiles/own/verify.sh": "exit 0\n"}},
		"one without": {unrun: []string{"dart"}, files: map[string]string{
			".ai/config.yaml": "profiles: [go, dart]\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n", ".ai/profiles/dart/profile.yaml": "checks: [tests]\n"}},
		"one that is not there": {broken: []string{"go"}, files: map[string]string{".ai/config.yaml": "profiles: [go]\n"}},
		"a layer over one Reel runs": {files: map[string]string{
			".ai/config.yaml": "profiles: [ours]\n", ".ai/profiles/ours/profile.yaml": "extends: go\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n"}},
		"a layer over none": {broken: []string{"ours"}, files: map[string]string{
			".ai/config.yaml": "profiles: [ours]\n", ".ai/profiles/ours/profile.yaml": "extends: go\n"}},
		"one whose table is wrong": {broken: []string{"go"}, unrun: []string{"dart"}, files: map[string]string{
			".ai/config.yaml": "profiles: [go, dart]\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\nchecks.nothing.covers: go\n", ".ai/profiles/dart/profile.yaml": "checks: [tests]\n"}},
		"a map that cannot be read": {maps: []string{".ai/verify/go.map"}, files: map[string]string{
			".ai/config.yaml": "profiles: [go]\nverify.full_run: ci\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n", ".ai/verify/go.map": "a.go ./...\nb.go\n"}},
		"the map of a layer": {maps: []string{".ai/verify/ours.map"}, files: map[string]string{
			".ai/config.yaml": "profiles: [ours]\nverify.full_run: ci\n", ".ai/profiles/ours/profile.yaml": "extends: go\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n",
			".ai/verify/go.map": "* ALL\n", ".ai/verify/ours.map": "a.go - ALL\n"}},
		// No run reads these.
		"a map where all runs here": {files: map[string]string{
			".ai/config.yaml": "profiles: [go]\n", ".ai/profiles/go/profile.yaml": "checks: [tests]\n", ".ai/verify/go.map": "b.go\n"}},
		"a map of a script that takes none": {files: map[string]string{
			".ai/config.yaml": "profiles: [own]\nverify.full_run: ci\n", ".ai/profiles/own/profile.yaml": "checks: [tests]\nscope: [changed]\n",
			".ai/profiles/own/verify.sh": "exit 0\n", ".ai/verify/own.map": "b.go\n"}},
	} {
		r, commit := newRepo(t, c.files)
		if got, err := FactsOf(ctx, r.root, commit, nil); err != nil || got.Unchecked != c.unchecked || !reflect.DeepEqual(got.Unrun, c.unrun) || !reflect.DeepEqual(got.Broken, c.broken) || !reflect.DeepEqual(got.Maps, c.maps) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	root := neverJig(t)
	p := proposed(t, root)
	if got, err := FactsOf(ctx, root, p.Base, nil); err != nil || !got.Unchecked {
		t.Errorf("before the plan: %+v, %v", got, err)
	}
	if got, err := FactsOf(ctx, root, p.Base, &p.Plan); err != nil || got.Unchecked || got.Unrun != nil || got.Broken != nil {
		t.Errorf("with the plan: %+v, %v", got, err)
	}
}

// What git cannot answer is an error, and what was read before it is kept.
func TestFactsThatCannotBeReadAreAnError(t *testing.T) {
	t.Parallel()
	r, _ := newRepo(t, map[string]string{"a": "a"})
	r.git("update-index", "--add", "--cacheinfo", "160000,"+r.git("rev-parse", "HEAD")+",lib")
	r.git("update-index", "--add", "--cacheinfo", "120000,"+r.git("rev-parse", "HEAD:a")+",.ai/config.yaml")
	r.git("commit", "-q", "-m", "a module")
	got, err := FactsOf(context.Background(), r.root, r.git("rev-parse", "HEAD"), nil)
	if err == nil || !strings.Contains(err.Error(), ".ai/config.yaml") || !reflect.DeepEqual(got, attach.Facts{Modules: []string{"lib"}}) {
		t.Errorf("%+v, %v", got, err)
	}
}
