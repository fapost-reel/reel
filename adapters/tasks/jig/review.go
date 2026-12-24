package jig

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The two files of a task's folder that a review leaves, see jigformat.
const (
	findingsFile = "findings"
	receiptFile  = "receipt"
)

// reviewTries is how often the two files are written again when somebody wrote in the meantime.
const reviewTries = 3

// WriteReview mirrors the findings into the task's ledger and signs its receipt, when there is one,
// and returns the findings that were changed through Jig and left so. The receipt goes first and
// names the ledger to be: a crash between the two reads as stale, never as read. Each file is
// replaced under a claim of Jig's revision, when it still holds what was read. Jig's own commands
// claim nothing, so a write of theirs in the very moment of the replacing can be lost.
func (a Tasks) WriteReview(root, id string, findings []jigformat.LedgerFinding, receipt *jigformat.Receipt) ([]string, error) {
	dir, err := filed(root, id)
	if err != nil {
		return nil, err
	}
	for range reviewTries {
		revision, _, err := revisions(root)
		if err != nil {
			return nil, err
		}
		ledger, had, err := readThere(filepath.Join(dir, findingsFile))
		if err != nil {
			return nil, err
		}
		merged, kept := jigformat.MergeLedger(ledger, findings)
		// Set when the receipt left in the folder is another's.
		var another error
		if receipt != nil {
			signed := *receipt
			before, after := "-", "-"
			if had {
				before = jigformat.BlobHash(signed.Tree, ledger)
			}
			if had || len(merged) > 0 {
				after = jigformat.BlobHash(signed.Tree, merged)
			}
			signed.Findings = after
			if signed.Design, err = pinnedDesign(dir, signed.Tree, signed.Approved); err != nil {
				return nil, err
			}
			path := filepath.Join(dir, receiptFile)
			old, was, err := readThere(path)
			if err != nil {
				return nil, err
			}
			content := jigformat.SignReceipt(old, signed, before)
			if !jigformat.Holds(content, signed) {
				another = nodes.ErrReceiptKept
			}
			if !bytes.Equal(content, old) {
				written, err := a.put(root, path, revision, content, old, was)
				if err != nil {
					return nil, err
				}
				if !written {
					continue
				}
				if revision, _, err = revisions(root); err != nil {
					return nil, err
				}
			}
		}
		if bytes.Equal(merged, ledger) {
			return kept, another
		}
		written, err := a.put(root, filepath.Join(dir, findingsFile), revision, merged, ledger, had)
		if err != nil {
			return nil, err
		}
		if written {
			return kept, another
		}
	}
	return nil, fmt.Errorf("%w: the review files of %s", nodes.ErrFileChanged, id)
}

// readThere is a file's content and whether there is one.
func readThere(path string) ([]byte, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return b, err == nil, err
}

// put replaces the file that held was, or makes it where there was none, under the claim of the
// revision. It reports false when somebody wrote in the meantime, and nothing was changed.
func (a Tasks) put(root, path string, revision int64, content, was []byte, had bool) (bool, error) {
	if had {
		return a.land(root, path, revision, content, was)
	}
	if err := os.MkdirAll(revisionDir(root), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return false, err
	}
	if a.beforeClaim != nil {
		a.beforeClaim()
	}
	if claimed, err := a.claim(root, revision); err != nil || !claimed {
		return false, err
	}
	// A link, unlike a rename, takes the place of no file that was made meanwhile.
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			err = nil
		}
		return false, err
	}
	a.bump(root)
	return true, nil
}

// pinnedDesign is the hash a receipt pins of a design, as Jig computes it: of the approved texts where
// there are any, else of design.md, and "-" without either.
func pinnedDesign(dir, like string, approved map[string][]byte) (string, error) {
	design, there := approved[designFile], approved != nil
	if !there {
		var err error
		if design, there, err = readThere(filepath.Join(dir, designFile)); err != nil || !there {
			return "-", err
		}
	}
	state, _, err := readThere(filepath.Join(dir, stateFile))
	if err != nil {
		return "", err
	}
	format := "sha1"
	if len(like) == sha256.Size*2 {
		format = "sha256"
	}
	texts := approved
	if texts == nil {
		texts = map[string][]byte{designFile: design}
	}
	return designHash(format, dir, string(classOf(value(jigformat.ParseFlat(state), "class"))), texts), nil
}

// LastFinding is the highest number the task's ledger holds, 0 without one.
func (a Tasks) LastFinding(root, id string) (int, error) {
	dir, err := filed(root, id)
	if err != nil {
		return 0, err
	}
	ledger, _, err := readThere(filepath.Join(dir, findingsFile))
	return jigformat.LastFinding(ledger), err
}

// Ledgers are the rows of every task's ledger. One that cannot be read is left out.
func (a Tasks) Ledgers(root string) (map[string][]jigformat.LedgerRow, error) {
	entries, err := os.ReadDir(tasksDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]jigformat.LedgerRow{}
	for _, e := range entries {
		dir, err := taskDir(root, e.Name())
		if err != nil {
			continue
		}
		if ledger, _, err := readThere(filepath.Join(dir, findingsFile)); err == nil && len(ledger) > 0 {
			out[e.Name()] = jigformat.ParseLedger(ledger)
		}
	}
	return out, nil
}
