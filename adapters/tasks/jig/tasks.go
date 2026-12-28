// Package jig keeps a project's task folders in Jig's format, under .ai/workspace/tasks.
package jig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	briefFile = "task.md"
	stateFile = "state"
)

// Tasks implements nodes.Tasks. Now is the clock that dates what it writes and ages the records of sessions; without
// one it is time.Now.
type Tasks struct {
	Now func() time.Time
	// written lets a test fail after a file of the gate.
	written func(file string) error
	// beforeClaim lets a test write between the reading of the queue and the claim of its revision.
	beforeClaim func()
}

func (a Tasks) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func tasksDir(root string) string { return filepath.Join(root, ".ai", "workspace", "tasks") }

// taskID is Jig's grammar of a task id. It begins with a letter or a digit, so "." and ".." and a
// path cannot be one.
var taskID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func taskDir(root, id string) (string, error) {
	if !taskID.MatchString(id) {
		return "", fmt.Errorf("%w: %q is not a task id", nodes.ErrInvalidTask, id)
	}
	return filepath.Join(tasksDir(root), id), nil
}

// filed is taskDir of a task that is there under exactly this id. A case-insensitive disk opens
// the folder of "a" for "A", and Reel would take them for two tasks.
func filed(root, id string) (string, error) {
	dir, err := taskDir(root, id)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(tasksDir(root))
	if err != nil {
		return "", notFound(err)
	}
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == id }) {
		return "", fmt.Errorf("%w: no task %s", nodes.ErrNotFound, id)
	}
	return dir, nil
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// brief renders a new task.md.
func brief(t nodes.NewTask) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", t.Title)
	if t.Spec != "" {
		fmt.Fprintf(&b, "Spec: %s\n\n", t.Spec)
	}
	fmt.Fprintf(&b, "## Goal\n\n%s\n", strings.TrimSpace(t.Goal))
	return []byte(b.String())
}

// newID reports whether a new task may have the id. It is stricter than what is read: the id names
// a branch, and git would refuse "a..b", "a." or "a.lock" only when the work is sent.
func newID(id string) bool {
	return taskID.MatchString(id) && len(id) <= 64 && !strings.Contains(id, "..") &&
		!strings.HasSuffix(id, ".") && !strings.HasSuffix(id, ".lock")
}

// Check says what Create would refuse, and writes nothing. It says all of it at once, so that a
// form can show each at its field.
func (a Tasks) Check(root string, t nodes.NewTask) error {
	var refused []error
	if !newID(t.ID) {
		refused = append(refused, fmt.Errorf("%w: %q", nodes.ErrInvalidID, t.ID))
	}
	// Only an id that may be had is looked for: another is no path, or longer than a name can be.
	if newID(t.ID) {
		switch _, err := os.Lstat(filepath.Join(tasksDir(root), t.ID)); {
		case err == nil:
			refused = append(refused, fmt.Errorf("%w: %s", nodes.ErrTaskExists, t.ID))
		case !errors.Is(err, fs.ErrNotExist):
			refused = append(refused, err)
		}
		if err := private(root, t.ID); err != nil {
			refused = append(refused, err)
		}
	}
	switch t.Depth {
	case "", process.Full, process.Lean:
	case process.Hotfix:
		if t.Class == process.T3 || t.Class == process.T4 {
			refused = append(refused, fmt.Errorf("%w: the hotfix route stops at T2: a %s fix runs its full route", nodes.ErrInvalidTask, t.Class))
		}
	default:
		refused = append(refused, fmt.Errorf("%w: a depth is full, lean or hotfix, not %q", nodes.ErrInvalidTask, t.Depth))
	}
	title := strings.TrimSpace(t.Title)
	if title == "" || strings.ContainsAny(title, "\n\r") {
		refused = append(refused, fmt.Errorf("%w: a task needs a title of one line", nodes.ErrInvalidTask))
	}
	// Without one the first step of its run judges it.
	if t.Class != "" && !t.Class.Valid() {
		refused = append(refused, fmt.Errorf("%w: a class is T0 to T4, not %q", nodes.ErrInvalidTask, t.Class))
	}
	if t.Spec != "" && !specValue(t.Spec) {
		refused = append(refused, fmt.Errorf("%w: %q is not what a Spec: line says", nodes.ErrInvalidTask, t.Spec))
	}
	text := brief(t)
	// Jig's queue passes over a task without a goal, for ever.
	if !hasGoal(text) {
		refused = append(refused, nodes.ErrNoGoal)
	}
	// What the queue would refuse for this text, before there is a folder to file.
	if _, err := levelOf(root, text); err != nil {
		refused = append(refused, err)
	}
	if err := a.sharedIssue(root, t.ID, text); err != nil {
		refused = append(refused, err)
	}
	return errors.Join(refused...)
}

// specValue reports whether a value is one line that Jig reads as a link to a specification.
func specValue(value string) bool {
	id, _ := jigformat.SpecLink([]byte("Spec: " + value))
	return id != "" && !strings.ContainsAny(value, "\n\r")
}

// Create builds the task's folder beside its place and renames it there, so that half a folder is
// never seen.
func (a Tasks) Create(root string, t nodes.NewTask) error {
	// A rename would replace an empty folder, and that is a task somebody is filing right now: Check
	// refuses a folder that is there.
	if err := a.Check(root, t); err != nil {
		return err
	}
	dir, err := taskDir(root, t.ID)
	if err != nil {
		return err
	}
	day := a.now().Format(time.DateOnly)
	state := jigformat.ParseFlat([]byte("created_at: " + day + "\nupdated_at: " + day + "\n"))
	// Jig's own, in its order: the last three have its checks ask for their records of the task.
	// Without a class Jig writes no line of it.
	fields := [][2]string{{"task_id", t.ID}}
	// As Jig: a pattern that cannot be read files the task without an issue.
	if pattern, err := a.IssuePattern(root); err == nil && pattern.Of(t.ID) != "" {
		fields = append(fields, [2]string{"issue", pattern.Of(t.ID)})
	}
	if t.Class != "" {
		fields = append(fields, [2]string{"class", string(t.Class)})
	}
	fields = append(fields, [][2]string{{"status", "active"}, {"knowledge_consolidated", "false"},
		{"route_evidence", "required"}, {"red_first", "required"}, {"context_guard", "required"}}...)
	// Without one the person's setting holds.
	if t.Depth != "" {
		fields = append(fields, [2]string{"route_depth", string(t.Depth)})
	}
	for _, f := range fields {
		if err := state.Set(f[0], f[1]); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(tasksDir(root), 0o755); err != nil {
		return err
	}
	// A leading dot is no task id, so Jig does not list the folder while it is built.
	tmp, err := os.MkdirTemp(tasksDir(root), ".reel-new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := errors.Join(
		os.Chmod(tmp, 0o755),
		os.WriteFile(filepath.Join(tmp, briefFile), brief(t), 0o644),
		os.WriteFile(filepath.Join(tmp, stateFile), state.Bytes(), 0o644),
	); err != nil {
		return err
	}
	err = os.Rename(tmp, dir)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", nodes.ErrTaskExists, t.ID)
	}
	return err
}

// Read reads the brief and what state says about the task.
func (a Tasks) Read(root, id string) (nodes.TaskFiles, error) {
	var out nodes.TaskFiles
	dir, err := filed(root, id)
	if err != nil {
		return out, err
	}
	out.Brief, err = os.ReadFile(filepath.Join(dir, briefFile))
	if err != nil {
		return out, notFound(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return out, notFound(err)
	}
	state := jigformat.ParseFlat(b)
	class, _ := state.Get("class")
	out.Class, out.StateDigest = classOf(class), digest(b)
	out.Status, _ = state.Get("status")
	out.Issue = value(state, "issue")
	out.Depth = process.Depth(value(state, "route_depth"))
	// As Jig reads them: words with commas or blanks between.
	domains, _ := state.Get("domains")
	out.Domains = strings.FieldsFunc(domains, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	return out, nil
}

// List is every task folder that can be read, with what its files say.
func (a Tasks) List(root string) ([]nodes.TaskInfo, error) {
	entries, err := os.ReadDir(tasksDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []nodes.TaskInfo
	// ReadDir gives them sorted by name, which is the id.
	for _, e := range entries {
		files, err := a.Read(root, e.Name())
		if err != nil {
			continue
		}
		out = append(out, nodes.TaskInfo{ID: e.Name(), Title: title(files.Brief, e.Name()), Class: files.Class, Status: files.Status, Issue: files.Issue, NoGoal: !hasGoal(files.Brief)})
	}
	return out, nil
}

// title is the first "# " heading of a brief, or the id when there is none.
func title(brief []byte, id string) string {
	for line := range strings.Lines(string(brief)) {
		if heading, ok := strings.CutPrefix(line, "# "); ok && strings.TrimSpace(heading) != "" {
			return strings.TrimSpace(heading)
		}
	}
	return id
}

// SetClass writes a class as Jig's "task set class" does: a lower one keeps the highest class the
// task came from and why, a way back up to that takes both out, and T3 or T4 ends a hotfix. It
// refuses when the file is not the one that was read, replaces it once and keeps every other line.
func (a Tasks) SetClass(root, id string, class process.Class, reason, expected string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, stateFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return notFound(err)
	}
	if digest(b) != expected {
		return fmt.Errorf("%w: %s", nodes.ErrFileChanged, path)
	}
	state := jigformat.ParseFlat(b)
	old, from := classOf(value(state, "class")), classOf(value(state, "class_lowered_from"))
	reason = strings.Join(strings.Fields(reason), " ")
	var set [][2]string
	switch {
	case !class.Valid():
		return fmt.Errorf("%w: %q is no class", nodes.ErrRefused, class)
	case class < old && reason == "":
		return fmt.Errorf("%w: lowering %s from %s to %s needs its reason", nodes.ErrRefused, id, old, class)
	case class < old:
		set = [][2]string{{"class_lowered_from", string(max(from, old))}, {"class_lowered_reason", reason}}
	case from != "" && class >= from:
		state.Delete("class_lowered_from")
		state.Delete("class_lowered_reason")
	}
	if (class == process.T3 || class == process.T4) && value(state, "route_depth") == string(process.Hotfix) {
		set = append(set, [2]string{"route_depth", string(process.Full)})
	}
	set = append(set, [2]string{"class", string(class)}, [2]string{"updated_at", a.now().Format(time.DateOnly)})
	for _, f := range set {
		if err := state.Set(f[0], f[1]); err != nil {
			return err
		}
	}
	return replace(path, state.Bytes())
}

// replace puts content in place of a file in one step.
func replace(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".reel-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func notFound(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", nodes.ErrNotFound, err)
	}
	return err
}

// IssuePattern is the project's task.issue_pattern, read from the checkout as `jig task new` reads it:
// another one would give a task another issue than Jig's.
func (a Tasks) IssuePattern(root string) (jigformat.IssuePattern, error) {
	config, err := readConfig(root)
	if err != nil {
		return jigformat.IssuePattern{}, err
	}
	return jigformat.IssuePatternOf(config)
}

// sharedIssue refuses an id that does not carry the issue the items of the task's specification
// share. A link to two specifications and a roadmap that is not there are another check's.
func (a Tasks) sharedIssue(root, id string, brief []byte) error {
	spec, conflict := jigformat.SpecLink(brief)
	if conflict || spec == "" {
		return nil
	}
	roadmap, err := os.ReadFile(roadmapPath(root, spec))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pattern, unreadable := a.IssuePattern(root)
	if err := jigformat.RefuseSharedIssue(pattern, unreadable != nil, spec, id, roadmap); err != nil {
		return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return nil
}
