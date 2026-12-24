package claudecode

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/verify"
)

// collect takes what the node wrote. Every process of the attempt is gone by now. until is when
// the attempt's time runs out.
func (a *attempt) collect(until time.Time) executors.Result {
	kind, name := artifacts.Questions, "out/"+questionsFile
	content, err := a.readResult(name)
	if errors.Is(err, fs.ErrNotExist) {
		kind, name = a.request.Output, "out/"+resultFile(a.request.Output)
		content, err = a.readResult(name)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && (len(content) == 0 || patched(kind) && strings.TrimSpace(string(content)) == ""):
		return failed(a.nothing(), "nothing was written to "+name)
	case err != nil:
		return failed(executors.Validation, name+": "+err.Error())
	}
	if patched(kind) {
		ctx, done := a.forGit(until)
		taken, refusal := a.change(ctx, string(content))
		heard := ctx.Err()
		done()
		// git ran what the tree told it to, under the mark of the attempt.
		if err := a.stop(); err != nil {
			a.stopErr = err
			return unproven(err)
		}
		switch {
		case refusal != nil && errors.Is(heard, context.Canceled):
			return executors.Result{Status: executors.Stopped}
		case refusal != nil && heard != nil:
			return failed(executors.Timeout, "the attempt ran out of its time while git took the change")
		case refusal != nil:
			return *refusal
		}
		content = taken
	}
	// Judge refuses it too; here it does not even leave the adapter.
	if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
		return failed(executors.Validation, "the artifact holds a secret: "+strings.Join(kinds, ", "))
	}
	// The result is Reel's to write where it ran the checks; questions stay the agent's.
	if a.report != nil && kind == a.request.Output {
		content = artifacts.Redact(verify.Document(*a.report, content))
	}
	return executors.Result{Status: executors.Completed, Kind: kind, Artifact: content}
}

// forGit bounds the taking of a change: git runs what the tree tells it to, which may never end.
// It hears Cancel and the attempt's limit, but has at least a minute when the CLI used the time.
func (a *attempt) forGit(until time.Time) (context.Context, context.CancelFunc) {
	atLeast := a.runtime.atLeast
	if atLeast == 0 {
		atLeast = time.Minute
	}
	if least := time.Now().Add(atLeast); until.Before(least) {
		until = least
	}
	ctx, done := context.WithDeadline(context.Background(), until)
	go func() {
		select {
		case <-a.cancelled:
			done()
		case <-ctx.Done():
		}
	}()
	return ctx, done
}

// patched says that Reel adds the patch of the tree to the report: consolidation changes files as
// an implementation does, and what it changed is sent with the rest.
func patched(kind artifacts.Kind) bool {
	return kind == artifacts.Change || kind == artifacts.Knowledge
}

// nothing is why a turn that ended well left no work: a refused tool explains it.
func (a *attempt) nothing() executors.ErrorKind {
	if len(a.stream.end.Denials) > 0 {
		return executors.Permission
	}
	return executors.MissingArtifact
}

// readResult reads a file of the output directory: a regular file of a bounded size with no other
// name, reached through no link. Anything else there could be somebody else's file, or block the
// reader.
func (a *attempt) readResult(name string) ([]byte, error) {
	if dir, err := a.root.Lstat("out"); err != nil || !dir.IsDir() {
		return nil, errors.New("the output directory was replaced")
	}
	return a.readPlain(name, resultLimit, errors.New("not a plain file of at most 1 MiB"))
}

// readPlain reads a regular file of the state directory of at most limit bytes of text, with no
// other name; refused is the error for any other thing.
func (a *attempt) readPlain(name string, limit int64, refused error) ([]byte, error) {
	info, err := a.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !plain(info, limit) {
		return nil, refused
	}
	file, err := a.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err = file.Stat(); err != nil || !plain(info, limit) {
		return nil, refused
	}
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	switch {
	case err != nil:
		return nil, err
	case int64(len(content)) > limit:
		return nil, refused
	case !utf8.Valid(content):
		return nil, errors.New("not text")
	}
	return content, nil
}

func plain(info fs.FileInfo, limit int64) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return info.Mode().IsRegular() && info.Size() <= limit && ok && stat.Nlink == 1
}
