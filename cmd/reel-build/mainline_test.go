package main

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/domain/builds"
)

// onRelease is an origin with a release that runs in data.
func onRelease(t *testing.T) (o *origin, data, release string) {
	t.Helper()
	was := reelsOwn
	t.Cleanup(func() { reelsOwn = was })
	o, data = newOrigin(t), t.TempDir()
	reelsOwn = githubs
	release = o.release("0.1.0")
	if err := o.make(data, "stable"); err != nil {
		t.Fatal(err, o.said.String())
	}
	o.ran, o.asked = nil, nil
	return o, data, release
}

func builtMain(t *testing.T, data string) (out []string) {
	t.Helper()
	list, err := (local.Folder{Data: data}).List()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range list {
		if b.Main != nil {
			out = append(out, b.Commit)
		}
	}
	return out
}

// The newest commit of main whose check passed is built, past those that are red or still checked; nothing is switched.
func TestMainTakesTheNewestCommitThatPassed(t *testing.T) {
	o, data, release := onRelease(t)
	o.commit("one", nil)
	two := o.commit("two", nil)
	o.checks[o.commit("three", nil)] = "failure"
	o.checks[o.commit("four", nil)] = "in_progress"
	if err := o.make(data, "main"); err != nil {
		t.Fatal(err, o.said.String())
	}
	folder := local.Folder{Data: data}
	b, err := folder.Read(two)
	if err != nil || b.Main == nil || b.Main.Holds != release || b.GitHub != builds.Passed || b.Mac != builds.Unknown || b.Release != nil {
		t.Fatalf("%+v %v %s", b, err, o.said.String())
	}
	if s, _, err := folder.Load(); err != nil || s.Current != release || s.Trying != nil {
		t.Errorf("%+v %v", s, err)
	}
	if o.did("make mac") || !strings.Contains(o.said.String(), "were not run") {
		t.Error(o.ran, o.said.String())
	}
	if _, err := builds.MayMoveToMain(builds.State{Current: release}, []builds.Build{b}, two); err != nil {
		t.Error(err)
	}
}

// A build of next of the same commit becomes one of main, and is not built twice.
func TestMainTakesABuildOfNext(t *testing.T) {
	o, data, _ := onRelease(t)
	tip := o.commit("one", nil)
	if err := o.make(data, "next"); err != nil {
		t.Fatal(err)
	}
	o.ran = nil
	if err := o.make(data, "main"); err != nil || o.did("make build") {
		t.Fatal(err, o.ran)
	}
	if got := builtMain(t, data); len(got) != 1 || got[0] != tip {
		t.Error(got)
	}
}

func TestWhatMainRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(o *origin, data string)
		says string
	}{
		"the tip is still checked":  {func(o *origin, _ string) { o.checks[o.commit("one", nil)] = "in_progress" }, "no commit of main"},
		"the tip is red":            {func(o *origin, _ string) { o.checks[o.commit("one", nil)] = "failure" }, "no commit of main"},
		"GitHub says nothing of it": {func(o *origin, _ string) { o.checks[o.commit("one", nil)] = "absent" }, "no commit of main"},
		"GitHub does not answer":    {func(o *origin, _ string) { o.commit("one", nil); o.github = "down" }, "GitHub cannot be asked"},
		"origin is another place":   {func(o *origin, _ string) { o.commit("one", nil); reelsOwn = "https://github.com/some/body" }, "takes over your records"},
		"there is no build to follow": {func(o *origin, data string) {
			o.commit("one", nil)
			mustRemove(o.t, (local.Folder{Data: data}).State())
		}, "make stable"},
		// The commit of the pull request passed a check of its own, its merge did not.
		"only the pull request is green": {func(o *origin, _ string) {
			o.merge("side", map[string]string{"x": "1"}, true)
			o.checks[o.tip()] = "failure"
		}, "no commit of main"},
		"main was rewritten": {func(o *origin, _ string) {
			o.git("reset", "--quiet", "--hard", "HEAD~1")
			o.commitOnly("other")
			o.git("push", "--quiet", "--force", "origin", "main")
		}, "main was rewritten"},
	} {
		t.Run(name, func(t *testing.T) {
			o, data, _ := onRelease(t)
			c.do(o, data)
			if err := o.make(data, "main"); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("%v: %s", err, o.said.String())
			}
			if got := builtMain(t, data); len(got) != 0 || o.did("make build") {
				t.Error("built", got)
			}
		})
	}
}

func TestMainWithNothingNewerDoesNothing(t *testing.T) {
	o, data, _ := onRelease(t)
	if err := o.make(data, "main"); err != nil || o.did("make build") || !strings.Contains(o.said.String(), "nothing newer") {
		t.Error(err, o.said.String())
	}
}
