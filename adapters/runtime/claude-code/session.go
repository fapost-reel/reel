package claudecode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// What Reel takes from the CLI's own files after a conversation: the session, to go on with, and what
// it cost. All of them lie where the agent could write, so each is read as its result is.

const (
	// memoryLimit bounds the session that is kept of a conversation.
	memoryLimit = 32 << 20
	// memoryHead begins a memory, before the id of the session and the CLI's own file of it.
	memoryHead = "reel-session "
	// sessionsDir is where the CLI keeps its sessions, one folder for each tree.
	sessionsDir = configDir + "/projects"
)

var (
	plainSession = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	notPlain     = regexp.MustCompile(`[^A-Za-z0-9]`)
)

// newSession is a random id in the form the CLI asks of one, a UUID of version 4.
func newSession() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// sessionIn is where the CLI looks for the session of a tree: its folder is named by the tree's path.
// The CLI cuts a very long name and adds a hash to it, and then finds nothing here and starts anew.
func sessionIn(tree, id string) string {
	return path.Join(sessionsDir, notPlain.ReplaceAllString(tree, "-"), id+".jsonl")
}

// recall takes a memory apart. One that is not one, or holds a known secret, is not gone on with.
func recall(memory []byte) (id string, said []byte, ok bool) {
	head, said, _ := bytes.Cut(memory, []byte("\n"))
	id, ok = strings.CutPrefix(string(head), memoryHead)
	ok = ok && plainSession.MatchString(id) && len(said) > 0 && len(said) <= memoryLimit && len(artifacts.FindSecrets(said)) == 0
	return id, said, ok
}

// session is the memory of the session of an id as the CLI left it, nil when it wrote none. No
// process of the conversation may run.
func (a *attempt) session(id string) ([]byte, error) {
	// The folders are looked through by their names, since the CLI's name for a tree is its own; a
	// link among them is not followed.
	for _, dir := range []string{configDir, sessionsDir} {
		if info, err := a.root.Lstat(dir); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	folder, err := a.root.Open(sessionsDir)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	entries, err := folder.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		said, err := a.readPlain(path.Join(sessionsDir, entry.Name(), id+".jsonl"), memoryLimit,
			errors.New("the session is not a plain file of at most 32 MiB, so it is not kept"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if kinds := artifacts.FindSecrets(said); len(kinds) > 0 {
			return nil, executors.SecretSaid{Why: fmt.Sprintf("what was said holds what looks like a secret (%s), so it is not kept", strings.Join(kinds, ", "))}
		}
		return append([]byte(memoryHead+id+"\n"), said...), nil
	}
	return nil, nil
}

// Remember gives the session a lost conversation left, after every process of it is stopped. The id
// is the one Reel noted when it started the conversation to be kept: one that was not leaves none.
func (r *Runtime) Remember(ctx context.Context, name string) ([]byte, error) {
	if !plainID.MatchString(name) {
		return nil, fmt.Errorf("claudecode: %q is not the id of an attempt", name)
	}
	data, err := filepath.EvalSymlinks(r.Data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Join(data, "state", name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := r.stop(ctx, name); err != nil {
		return nil, fmt.Errorf("claudecode: %w: %w", workspace.ErrAlive, err)
	}
	a := &attempt{runtime: r, root: root}
	noted, err := a.readPlain(sessionFile, 64, errors.New("the note of the session is not one"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(string(noted))
	if !plainSession.MatchString(id) {
		return nil, errors.New("the note of the session is not one")
	}
	return a.session(id)
}

// cost is what the CLI last told its status line the session cost. A CLI prints 0 for what it has
// not counted, so 0 is no figure (feature-cli-capabilities).
func (a *attempt) cost() (usd float64, known bool) {
	content, err := a.readPlain(statusFile, resultLimit, errors.New("not a plain file"))
	if err != nil {
		return 0, false
	}
	var status struct {
		Cost struct {
			Total *float64 `json:"total_cost_usd"`
		} `json:"cost"`
	}
	if json.Unmarshal(content, &status) != nil || status.Cost.Total == nil {
		return 0, false
	}
	if usd = *status.Cost.Total; !(usd > 0) || math.IsInf(usd, 0) {
		return 0, false
	}
	return usd, true
}
