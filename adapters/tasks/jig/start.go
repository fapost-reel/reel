package jig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// What `jig task start` refuses, a start by hand refuses too, and what a live session of Jig
// holds: Reel would work beside it on the same task or in the same checkout.

// MayStart says why a person may not start a run of the task in the checkout.
func (a Tasks) MayStart(root, id string) error {
	if err := a.MayStartAside(root, id); err != nil {
		return err
	}
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	return a.checkoutFree(root, id, ttl)
}

// MayStartAside says why no run of the task may be started, whatever works in the checkout.
func (a Tasks) MayStartAside(root, id string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return notFound(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, briefFile))
	if err != nil {
		return notFound(err)
	}
	state := jigformat.ParseFlat(b)
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	class := classOf(value(state, "class"))
	switch {
	case value(state, "status") != "active":
		return fmt.Errorf("%w: the status of %s is %q in Jig, and only an active task is started: choose another task", nodes.ErrRefused, id, value(state, "status"))
	case value(state, "paused") == "true":
		return fmt.Errorf("%w: %s is paused in Jig: resume it with `jig task resume %s`, then run again", nodes.ErrRefused, id, id)
	case value(state, "branch") != "" && value(state, "base_commit") != "":
		return fmt.Errorf("%w: %s was started in Jig on the branch %s: finish it there", nodes.ErrRefused, id, value(state, "branch"))
	case isRelease(id, value(state, "notes_through")):
		return errRelease
	case a.holder(root, id, ttl) != nil:
		return fmt.Errorf("%w: a session of Jig works on %s: wait until it has finished, then run again", nodes.ErrRefused, id)
	case (class == process.T3 || class == process.T4) && !hasGoal(text):
		return fmt.Errorf("%w: %s is %s and has no goal: write it under ## Goal in its task.md, then run again", nodes.ErrRefused, id, class)
	}
	return onNoEpic(root, text, "start the task in Jig with `jig task start "+id+"`")
}

// errRelease refuses a run of a release's task: Reel prepares a release on a page of its own.
var errRelease = fmt.Errorf("%w: It is a release: it is prepared on the page Release.", nodes.ErrRefused)

// MayStartNew is MayStart of a task that is about to be made: what can be known of it before.
func (a Tasks) MayStartNew(root string, t nodes.NewTask) error {
	if isRelease(t.ID, "") {
		return errRelease
	}
	if err := onNoEpic(root, brief(t), "add it to the queue and start it in Jig, or take the Spec: line out"); err != nil {
		return err
	}
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	return a.checkoutFree(root, t.ID, ttl)
}

// MayFix says what Jig's files hold against a small fix of the task, one that is there or about to
// be made. It works in a tree of Reel's own, so what a session of Jig does in the checkout is
// nothing to it.
func (a Tasks) MayFix(root string, t nodes.NewTask) error {
	text := brief(t)
	switch dir, err := filed(root, t.ID); {
	case err == nil:
		if text, err = os.ReadFile(filepath.Join(dir, briefFile)); err != nil {
			return notFound(err)
		}
		state, err := os.ReadFile(filepath.Join(dir, stateFile))
		if err != nil {
			return notFound(err)
		}
		if isRelease(t.ID, value(jigformat.ParseFlat(state), "notes_through")) {
			return errRelease
		}
	case !errors.Is(err, nodes.ErrNotFound):
		return err
	case isRelease(t.ID, ""):
		return errRelease
	}
	return onNoEpic(root, text, "start the task in Jig, or take the Spec: line out")
}

// onNoEpic refuses a task whose work Jig would send into the epic of its specification, or could
// not say where to. Reel sends everything into the main branch. instead is what to do then.
func onNoEpic(root string, brief []byte, instead string) error {
	spec, conflict := jigformat.SpecLink(brief)
	if conflict {
		return fmt.Errorf("%w: the task links to more than one specification: keep one Spec: line", nodes.ErrRefused)
	}
	if spec == "" {
		return nil
	}
	roadmap, err := os.ReadFile(filepath.Join(root, ".ai", "specs", spec, "roadmap.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: the task links to the specification %s, and the checkout has no roadmap.md of it: switch to a branch that has it, then run again", nodes.ErrRefused, spec)
	}
	if err != nil {
		return err
	}
	epic, conflict := jigformat.Epic(roadmap)
	switch {
	case conflict:
		return fmt.Errorf("%w: the specification %s declares more than one epic: keep one Epic: line", nodes.ErrRefused, spec)
	case epic == "open":
		return fmt.Errorf("%w: the specification %s builds on an epic, and Reel cannot send work into an epic yet, it would go into the main branch: %s", nodes.ErrRefused, spec, instead)
	case epic != "":
		return fmt.Errorf("%w: the specification %s marks its epic finished: link the task to another specification", nodes.ErrRefused, spec)
	}
	return nil
}

// checkoutFree refuses while a session of Jig works in the checkout on another task: what it
// writes would be taken for the work of Reel's run. As Jig has it: a live record of a task that is
// not closed and whose branch is checked out here.
func (a Tasks) checkoutFree(root, id string, ttl time.Duration) error {
	head, err := os.ReadFile(filepath.Join(root, ".git", "HEAD"))
	branch, on := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if err != nil || !on {
		return nil
	}
	dir := filepath.Join(root, ".ai", "runtime", "working")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	now := a.now().Unix()
	for _, e := range entries {
		name := e.Name()
		if name == id || !taskID.MatchString(name) {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || now-info.ModTime().Unix() > int64(ttl/time.Second) {
			continue
		}
		if record, err := os.ReadFile(path); err == nil && jigformat.Ended(record) {
			continue
		}
		task, err := filed(root, name)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(task, stateFile))
		if err != nil {
			continue
		}
		state := jigformat.ParseFlat(b)
		switch value(state, "status") {
		case "consolidated", "abandoned", "archived":
			continue
		}
		if value(state, "branch") == branch {
			return &nodes.CheckoutBusy{Kind: nodes.BusySession, Task: name}
		}
	}
	return nil
}
