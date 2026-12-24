package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// waiveDecision is a person's word that one script's refusal at one gate is set aside for the task.
// Its choice is "hooks.<gate> <path>".
const waiveDecision = "waive"

// Waiver is a refusal of a script that a person set aside.
type Waiver struct{ Gate, Path, Reason string }

// Waivers are those of the run's chain, the last reason of each.
func Waivers(tx Tx, r Run) (out []Waiver, err error) {
	runs, err := chain(tx, r)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		list, err := tx.Decisions(run.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			gate, path, found := strings.Cut(strings.TrimPrefix(d.Choice, "hooks."), " ")
			if d.Kind != waiveDecision || !found {
				continue
			}
			w := Waiver{gate, path, d.Reason}
			if i := slices.IndexFunc(out, func(x Waiver) bool { return x.Gate == gate && x.Path == path }); i >= 0 {
				out[i] = w
			} else {
				out = append(out, w)
			}
		}
	}
	return out, nil
}

// Waive is a person's word that a script's refusal does not hold for this task. When every refusal
// the run waits on is set aside and nothing else is red, its stage is taken again: the script runs
// all the same, and only its verdict is set aside.
func (e *Engine) Waive(ctx context.Context, run, gate, path, reason string) error {
	reason = oneLine(reason)
	if reason == "" {
		return fmt.Errorf("%w: a refusal is set aside with a reason", ErrRefused)
	}
	// It goes into the document, the commit and the pull request.
	if kinds := artifacts.FindSecrets([]byte(reason)); len(kinds) > 0 {
		return fmt.Errorf("%w: the reason holds what looks like a secret (%s): take it out, then try again", ErrRefused, strings.Join(kinds, ", "))
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedVerification, NeedHooks)
		if err != nil {
			return err
		}
		if n.Output == "" {
			return fmt.Errorf("%w: no script of this stop refused", ErrRefused)
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		content, err := c.content.Get(c.ctx, a.Digest)
		if err != nil {
			return err
		}
		refused := artifacts.RefusedHooks(content)
		if !slices.Contains(refused, artifacts.RefusedHook{Gate: gate, Path: path}) {
			return fmt.Errorf("%w: this run waits on no script %s of hooks.%s", ErrRefused, path, gate)
		}
		choice := "hooks." + gate + " " + path
		d := Decision{Scope: nodeScope(&r, &n), Kind: waiveDecision, Question: "Set aside the refusal of " + path + " at " + gate + "?",
			Options: []string{choice, "keep"}, Choice: choice, Reason: reason}
		if err := c.decide(d); err != nil {
			return err
		}
		waived, err := Waivers(c, r)
		if err != nil {
			return err
		}
		set := func(h artifacts.RefusedHook) bool {
			return slices.ContainsFunc(waived, func(w Waiver) bool { return w.Gate == h.Gate && w.Path == h.Path })
		}
		if !artifacts.OnlyHooks(content) || slices.ContainsFunc(refused, func(h artifacts.RefusedHook) bool { return !set(h) }) {
			return nil
		}
		stage, _ := r.Route.Stage(n.Stage)
		if err := c.newNode(&r, stage, n.Inputs, n.ID); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}

// documentNames are Jig's names of a task's documents.
var documentNames = map[artifacts.Kind]string{
	artifacts.Brief: "task.md", artifacts.Discovery: "discovery.md", artifacts.Specification: "spec.md",
	artifacts.Alternatives: "alternatives.md", artifacts.Design: "design.md", artifacts.Plan: "plan.md", artifacts.Verification: "verification.md",
}

// Documents are what there is of the task's documents for the run's scripts to read, under Jig's
// names.
func (e *Engine) Documents(ctx context.Context, run string) (out map[string][]byte, err error) {
	digests := map[string]string{}
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		steps, err := (&change{Tx: tx}).history(&r)
		if err != nil {
			return err
		}
		brief, err := tx.Artifact(r.Brief)
		if err != nil {
			return err
		}
		digests[documentNames[artifacts.Brief]] = brief.Digest
		for _, s := range steps {
			if name := documentNames[s.made.Kind]; name != "" {
				digests[name] = s.made.Digest
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out = map[string][]byte{}
	for name, digest := range digests {
		if out[name], err = e.Content.Get(ctx, digest); err != nil {
			return nil, err
		}
	}
	return out, nil
}
