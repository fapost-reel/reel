package jig

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	specFile         = "spec.md"
	alternativesFile = "alternatives.md"
	designFile       = "design.md"
	answersFile      = "gate-answers"
)

// SetGate writes what a task's files say about its gate, so that Jig computes where the gate stands
// itself: the documents as they were shown, a line in gate-answers for each answer, then the keys of
// state. Every step leaves alone what is there already, so a write that broke off is repeated whole.
func (a Tasks) SetGate(root, id string, g nodes.GateRecord) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	written := func(file string) error {
		if a.written == nil {
			return nil
		}
		return a.written(file)
	}
	// Somebody else's document is not written over, and nothing of the gate is written beside it: so
	// every file is looked at before the first is written.
	var changed []string
	for _, name := range []string{specFile, alternativesFile, designFile} {
		text, shown := g.Texts[name]
		if !shown {
			continue
		}
		path := filepath.Join(dir, name)
		old, there, err := readThere(path)
		switch {
		case err != nil:
			return err
		case there && bytes.Equal(old, text):
		case there && !slices.Contains(g.Shown[name], digest(old)):
			return fmt.Errorf("%w: %s is not a document Reel showed", nodes.ErrFileChanged, path)
		}
		changed = append(changed, name)
	}
	for _, name := range changed {
		path := filepath.Join(dir, name)
		if old, there, err := readThere(path); err != nil {
			return err
		} else if !there || !bytes.Equal(old, g.Texts[name]) {
			if err := replace(path, g.Texts[name]); err != nil {
				return err
			}
		}
		if err := written(name); err != nil {
			return err
		}
	}
	state, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return notFound(err)
	}
	format := objectFormat(root)
	class := classOf(value(jigformat.ParseFlat(state), "class"))
	hashOf := func(texts map[string][]byte) string { return designHash(format, dir, string(class), texts) }
	if err := addAnswers(filepath.Join(dir, answersFile), g.Answers, hashOf); err != nil {
		return err
	}
	if err := written(answersFile); err != nil {
		return err
	}
	if g.Decision == nil {
		return nil
	}
	if err := a.setGateState(filepath.Join(dir, stateFile), g.StateDigest, [][2]string{
		{"gate", g.Decision.State}, {"gate_design", hashOf(g.Decision.Texts)}, {"gate_by", g.Decision.By},
	}); err != nil {
		return err
	}
	return written(stateFile)
}

// addAnswers adds the lines of gate-answers that are not there, as Jig writes them.
func addAnswers(path string, answers []nodes.GateAnswer, hashOf func(map[string][]byte) string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out := string(b)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	for _, a := range answers {
		// An answer is always a person's.
		line := a.At.UTC().Format(time.RFC3339) + "\t" + hashOf(a.Texts) + "\thuman\t" + strings.Join(strings.Fields(a.Words), " ") + "\n"
		if !strings.Contains("\n"+out, "\n"+line) {
			out += line
		}
	}
	if out == string(b) {
		return nil
	}
	return replace(path, []byte(out))
}

// setGateState writes the gate keys of state in one replacement, and nothing when they hold
// already.
func (a Tasks) setGateState(path, expected string, keys [][2]string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return notFound(err)
	}
	state := jigformat.ParseFlat(b)
	if !slices.ContainsFunc(keys, func(k [2]string) bool { return value(state, k[0]) != k[1] }) {
		return nil
	}
	if digest(b) != expected {
		return fmt.Errorf("%w: %s", nodes.ErrFileChanged, path)
	}
	for _, k := range append(keys, [2]string{"updated_at", a.Now().Format(time.DateOnly)}) {
		if err := state.Set(k[0], k[1]); err != nil {
			return err
		}
	}
	return replace(path, state.Bytes())
}

// designHash is Jig's name of a design: git's hash of the line "design.md <hash of the file>", at T4
// with a line for spec.md and alternatives.md where they are. A text is taken from texts where it
// holds it, and else from the folder.
func designHash(format, dir, class string, texts map[string][]byte) string {
	lines := designFile + " " + blobHash(format, texts[designFile]) + "\n"
	if class == "T4" {
		for _, name := range []string{specFile, alternativesFile} {
			text, there := texts[name]
			if !there {
				var err error
				text, there, err = readThere(filepath.Join(dir, name))
				there = there && err == nil
			}
			if there {
				lines += name + " " + blobHash(format, text) + "\n"
			}
		}
	}
	return blobHash(format, []byte(lines))
}

func blobHash(format string, content []byte) string {
	var h hash.Hash = sha1.New()
	if format == "sha256" {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

// objectFormat is the hash the project's repository names its objects by; sha1 outside one, as Jig
// takes it.
func objectFormat(root string) string {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	out, err := git(ctx, root, "rev-parse", "--show-object-format").Output()
	if err != nil {
		return "sha1"
	}
	return strings.TrimSpace(string(out))
}
