package nodes

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/process"
)

// Judge says how an attempt of a stage ended, from what its runtime returned. A runtime that
// reports success without an artifact of the right form did not succeed. asked is what a verification is held to,
// empty for any other stage.
func Judge(stage process.Stage, r executors.Result, asked artifacts.Asked) (AttemptStatus, executors.Failure) {
	f := r.Failure
	switch r.Status {
	case executors.Completed:
		switch {
		case len(r.Artifact) == 0:
			return AttemptFailed, executors.Failure{Kind: executors.MissingArtifact, Message: "the runtime reported success and wrote no artifact"}
		// What Reel writes when a script of the project refused stands for the knowledge or the
		// sending, and only at a stage the scripts guard.
		case r.Kind != stage.Output && r.Kind != artifacts.Questions && !(r.Kind == artifacts.Refusal && refusable(stage)):
			return AttemptFailed, executors.Failure{Kind: executors.Validation, Message: fmt.Sprintf("the stage %s writes a %s, not a %q", stage.Name, stage.Output, r.Kind)}
		}
		// Before the form check, whose message may quote the content, and before anything is stored.
		if named := artifacts.NameSecrets(r.Artifact); named != "" {
			return AttemptFailed, executors.Failure{Kind: executors.Validation, Message: "the artifact " + artifacts.HoldsSecret + ": " + named}
		}
		if err := artifacts.Check(r.Kind, r.Artifact); err != nil {
			return AttemptFailed, executors.Failure{Kind: executors.Validation, Message: err.Error()}
		}
		if r.Kind == artifacts.Verification {
			if err := grounded(stage, r, asked); err != nil {
				return AttemptFailed, executors.Failure{Kind: executors.Validation, Message: err.Error()}
			}
		}
		// Judging a class asks one thing: the task's readings, each with its class.
		if stage.Output == artifacts.Classification && r.Kind == artifacts.Questions {
			if asked, _ := artifacts.ParseQuestions(r.Artifact); len(asked) > 1 {
				return AttemptFailed, executors.Failure{Kind: executors.Validation, Message: fmt.Sprintf("the stage %s asks one question, not %d", stage.Name, len(asked))}
			}
		}
		return AttemptCompleted, executors.Failure{}
	case executors.Failed:
		if f.Kind == "" {
			f.Kind = executors.Unknown
		}
		return AttemptFailed, f
	case executors.Stopped:
		f.Kind = executors.Cancelled
		return AttemptCancelled, f
	}
	f.Kind = executors.Unknown
	return AttemptUnknown, f
}

// grounded holds a verification to what its stage asks of its result. A run begun before knows no
// "unproven". That a port of this Mac is needed, and what could not run here, is Reel's to say alone.
func grounded(stage process.Stage, r executors.Result, asked artifacts.Asked) error {
	if !r.Framed && (slices.Contains(strings.Split(string(r.Artifact), "\n"), artifacts.NeedsPort) || len(artifacts.CannotRun(r.Artifact)) > 0) {
		return errors.New(artifacts.NoGrounds + ": it holds a line that only Reel writes")
	}
	if stage.Grounds {
		asked.Named = stage.Named
		return artifacts.CheckGrounds(r.Artifact, r.Framed, asked)
	}
	if result, _ := jigformat.ParseDocument(r.Artifact).Get("result"); result == "unproven" {
		return artifacts.NoResult(artifacts.Verification)
	}
	return nil
}

// refusable reports whether a refusal of the project's scripts can stand for the stage's output. A
// verification says so itself.
func refusable(s process.Stage) bool { return s.Gate() == "consolidate" || s.Gate() == "ship" }
