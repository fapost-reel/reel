package jig

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// closeTries is how often a status is written again when somebody wrote in the meantime.
const closeTries = 3

// Close marks a task consolidated, with the knowledge decision, as Jig does for a change that was
// merged.
func (a Tasks) Close(root, id string) error {
	return a.restate(root, id, "consolidated", closable, [2]string{"knowledge_consolidated", "true"})
}

// restate writes a status into a task's state, with what goes beside it: the file is rewritten once,
// under the claim of Jig's revision. A task in that status is left as it is; refuse says why one may
// not be written.
func (a Tasks) restate(root, id, status string, refuse func(dir string, state *jigformat.Flat) error, beside ...[2]string) error {
	return a.rewrite(root, id, "status", status, refuse, beside...)
}

// rewrite sets one key of a task's state, and those beside it, unless it has the value already.
func (a Tasks) rewrite(root, id, key, to string, refuse func(dir string, state *jigformat.Flat) error, beside ...[2]string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, stateFile)
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	for range closeTries {
		// The revision first: a write that lands after it is seen by the claim.
		revision, _, err := revisions(root)
		if err != nil {
			return err
		}
		before, err := os.ReadFile(path)
		if err != nil {
			return notFound(err)
		}
		state := jigformat.ParseFlat(before)
		if value(state, key) == to {
			return nil
		}
		if err := refuse(dir, state); err != nil {
			return err
		}
		// Not a refusal: the session ends, and the write is tried again.
		if a.holder(root, id, ttl) != nil {
			return fmt.Errorf("a session of Jig works on %s", id)
		}
		for _, f := range append(beside, [2]string{key, to}, [2]string{"updated_at", a.Now().Format(time.DateOnly)}) {
			if err := state.Set(f[0], f[1]); err != nil {
				return err
			}
		}
		if written, err := a.land(root, path, revision, state.Bytes(), before); err != nil || written {
			return err
		}
	}
	return fmt.Errorf("%w: %s", nodes.ErrFileChanged, path)
}

// closable refuses what a person has to close: a task given up, one without a class, one whose route
// Jig asks evidence of and whose receipt names no review of it, a hotfix of T2 apart, such a T3 also
// without a yes to its design.md as it is, a T4 without the records of its route, and one with a P0
// or a P1 still open or fixed in its ledger.
func closable(dir string, state *jigformat.Flat) error {
	status, class := value(state, "status"), classOf(value(state, "class"))
	switch {
	case status == "abandoned" || status == "archived":
		return fmt.Errorf("%w: the task is %s", nodes.ErrRefused, status)
	case class == "":
		return fmt.Errorf("%w: the task has no class", nodes.ErrRefused)
	case class == process.T4:
		if err := recorded(dir, state); err != nil {
			return err
		}
	// Jig's route of a hotfix has no review to ask a receipt of.
	case class >= process.T2 && value(state, "route_evidence") == "required" &&
		!(class == process.T2 && value(state, "route_depth") == "hotfix"):
		review := "review"
		if class == process.T3 {
			review = "architecture-review"
		}
		receipt, _, err := readThere(filepath.Join(dir, receiptFile))
		if err != nil {
			return err
		}
		if !slices.Contains(jigformat.ReceiptStages(receipt), review) {
			return fmt.Errorf("%w: the task has no receipt of its %s, which Jig asks of a %s", nodes.ErrRefused, review, class)
		}
		if class == process.T3 {
			if err := approved(dir, state, class); err != nil {
				return err
			}
		}
	}
	ledger, _, err := readThere(filepath.Join(dir, findingsFile))
	if err != nil {
		return err
	}
	for _, f := range jigformat.ParseLedger(ledger) {
		if (f.Severity == "P0" || f.Severity == "P1") && (f.Status == "open" || f.Status == "fixed") {
			return fmt.Errorf("%w: the %s %s of the task is %s", nodes.ErrRefused, f.Severity, f.ID, f.Status)
		}
	}
	return nil
}

// recorded refuses a T4 without what Jig asks of one: a receipt of its review over the design, the
// specification and the alternatives as they are, always, and where Jig asks evidence of the route,
// the two documents and a yes to the three.
func recorded(dir string, state *jigformat.Flat) error {
	receipt, _, err := readThere(filepath.Join(dir, receiptFile))
	if err != nil {
		return err
	}
	if !slices.Contains(jigformat.ReceiptStages(receipt), "review") {
		return fmt.Errorf("%w: the task has no receipt of its review, which Jig asks of a T4", nodes.ErrRefused)
	}
	pinned, _ := jigformat.ParseFlat(receipt).Get("design")
	now, err := designNow(dir, pinned, process.T4)
	if err != nil {
		return err
	}
	if now == "" || pinned != now {
		return fmt.Errorf("%w: the design, the specification or the alternatives of the task changed since its review", nodes.ErrRefused)
	}
	if value(state, "route_evidence") != "required" {
		return nil
	}
	for _, name := range []string{specFile, alternativesFile} {
		text, _, err := readThere(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if len(text) == 0 {
			return fmt.Errorf("%w: the task has no %s, which Jig asks of a T4", nodes.ErrRefused, name)
		}
	}
	return approved(dir, state, process.T4)
}

// designNow is Jig's name of the design as the folder has it, in the kind of hash like is of, or ""
// without a design.md.
func designNow(dir, like string, class process.Class) (string, error) {
	design, there, err := readThere(filepath.Join(dir, designFile))
	if err != nil || !there {
		return "", err
	}
	format := "sha1"
	if len(like) == sha256.Size*2 {
		format = "sha256"
	}
	return designHash(format, dir, string(class), map[string][]byte{designFile: design}), nil
}

// approved refuses a T3 or a T4 without a yes to its design as it is, as Jig does.
func approved(dir string, state *jigformat.Flat, class process.Class) error {
	pinned := value(state, "gate_design")
	now, err := designNow(dir, pinned, class)
	if err != nil {
		return err
	}
	if value(state, "gate") != "approved" || now == "" || pinned != now {
		return fmt.Errorf("%w: the task has no yes to its design.md as it is, which Jig asks of a %s", nodes.ErrRefused, class)
	}
	return nil
}
