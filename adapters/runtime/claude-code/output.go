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
)

// collect takes what the node wrote. Every process of the attempt is gone by now.
func (a *attempt) collect(ctx context.Context) executors.Result {
	kind, name := artifacts.Questions, "out/"+questionsFile
	content, err := a.readResult(name)
	if errors.Is(err, fs.ErrNotExist) {
		kind, name = a.request.Output, "out/"+resultFile(a.request.Output)
		content, err = a.readResult(name)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && (len(content) == 0 || kind == artifacts.Change && strings.TrimSpace(string(content)) == ""):
		return failed(a.nothing(), "nothing was written to "+name)
	case err != nil:
		return failed(executors.Validation, name+": "+err.Error())
	}
	if kind == artifacts.Change {
		var refused *executors.Result
		// git runs what the tree tells it to, which may never end.
		bounded, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		content, refused = a.change(bounded, string(content))
		// git ran what the tree told it to, under the mark of the attempt.
		if err := a.stop(); err != nil {
			a.stopErr = err
			return unproven(err)
		}
		if refused != nil {
			return *refused
		}
	}
	// Judge refuses it too; here it does not even leave the adapter.
	if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
		return failed(executors.Validation, "the artifact holds a secret: "+strings.Join(kinds, ", "))
	}
	return executors.Result{Status: executors.Completed, Kind: kind, Artifact: content}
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
	refused := errors.New("not a plain file of at most 1 MiB")
	info, err := a.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !plain(info) {
		return nil, refused
	}
	file, err := a.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err = file.Stat(); err != nil || !plain(info) {
		return nil, refused
	}
	content, err := io.ReadAll(io.LimitReader(file, resultLimit+1))
	switch {
	case err != nil:
		return nil, err
	case len(content) > resultLimit:
		return nil, refused
	case !utf8.Valid(content):
		return nil, errors.New("not text")
	}
	return content, nil
}

func plain(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return info.Mode().IsRegular() && info.Size() <= resultLimit && ok && stat.Nlink == 1
}
