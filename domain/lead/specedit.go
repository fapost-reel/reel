package lead

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// An agent's edit of a specification goes the way a set of roadmap edits does, after the person's press:
// one commit, one branch and one pull request. The draft keeps each file as it was; a file that is
// another by then is not sent, and the edits are never applied again to the moved text.

const (
	// specFileLimit is how large a file of a draft may be, specEditLimit how many edits it takes.
	specFileLimit = 256 << 10
	specEditLimit = 50
)

var errNoSpecEdits = fmt.Errorf("%w: this Reel sends no edits of a specification", nodes.ErrRefused)

const specFileName, roadmapFileName = "spec.md", "roadmap.md"

// specFiles are the files of a specification an edit may change, as a commit holds them.
func specFiles(s jigformat.SpecFiles) map[string]string {
	return map[string]string{specFileName: string(s.Spec), roadmapFileName: string(s.Roadmap)}
}

// DraftSpec applies an agent's replacements to the files of a specification on the default branch and
// gives the draft. It reads the branch and writes nothing.
func (l *Leader) DraftSpec(ctx context.Context, project, spec string, edits []nodes.SpecEdit) (nodes.SpecDraft, error) {
	var none nodes.SpecDraft
	refuse := func(format string, args ...any) (nodes.SpecDraft, error) {
		return none, fmt.Errorf("%w: "+format, append([]any{nodes.ErrRefused}, args...)...)
	}
	switch {
	case l.Publisher == nil:
		return none, errNoSpecEdits
	case len(edits) == 0:
		return refuse("there is no edit")
	case len(edits) > specEditLimit:
		return refuse("a draft takes at most %d edits", specEditLimit)
	}
	// A person waits for the answer of an agent, and no press waits for this one.
	ctx, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	c, err := l.teamBase(ctx, project)
	if err != nil {
		return none, err
	}
	main, err := l.specAt(ctx, c.project.Path, c.base, spec)
	if err != nil {
		return none, err
	}
	why, err := l.blocked(ctx, c.project, c.to, main, c.base)
	if err != nil {
		return refuse("%w", err)
	}
	if why != "" {
		return refuse("%s", why)
	}

	before := specFiles(main)
	after := specFiles(main)
	for i, e := range edits {
		text, ok := after[e.File]
		if !ok {
			return refuse("edit %d: the file is spec.md or roadmap.md", i+1)
		}
		if e.Old == "" {
			return refuse("edit %d: old is empty", i+1)
		}
		if n := strings.Count(text, e.Old); n != 1 {
			return refuse("edit %d: old is in %s %d times; give text that is there exactly once", i+1, e.File, n)
		}
		after[e.File] = strings.Replace(text, e.Old, e.New, 1)
	}
	d := nodes.SpecDraft{ID: spec, Commit: c.base}
	for _, name := range []string{specFileName, roadmapFileName} {
		switch {
		case after[name] == before[name]:
		case !utf8.ValidString(before[name]) || !utf8.ValidString(after[name]):
			return refuse("%s is not text (UTF-8), so it cannot be drafted", name)
		case len(after[name]) > specFileLimit:
			return refuse("%s would be larger than 256 KB", name)
		default:
			d.Files = append(d.Files, nodes.DraftFile{Path: ".ai/specs/" + spec + "/" + name, Before: before[name], After: after[name]})
		}
	}
	if len(d.Files) == 0 {
		return refuse("the edits change nothing")
	}
	for i, e := range edits {
		if kinds := artifacts.FindSecrets([]byte(e.New)); len(kinds) > 0 {
			return refuse("edit %d holds what looks like a secret (%s)", i+1, strings.Join(kinds, ", "))
		}
	}
	// A private key is known by its header, which may stand outside the edit that brings the rest.
	for _, f := range d.Files {
		if kinds := artifacts.AddedSecrets([]byte(f.Before), []byte(f.After)); len(kinds) > 0 {
			return refuse("%s would hold what looks like a secret (%s)", f.Path, strings.Join(kinds, ", "))
		}
	}
	if err := l.guardSpec(ctx, c.project, main, d); err != nil {
		return none, err
	}
	return d, nil
}

// specAt is a specification of a commit with a spec.md and a roadmap.md that can be read.
func (l *Leader) specAt(ctx context.Context, root, commit, id string) (jigformat.SpecFiles, error) {
	files, err := l.Engine.Source.Specs(ctx, root, commit)
	if err != nil {
		return jigformat.SpecFiles{}, err
	}
	spec, ok := specOf(files, id)
	if !ok {
		return spec, fmt.Errorf("%w: the default branch holds no specification %s whose spec.md and roadmap.md can be read", nodes.ErrRefused, id)
	}
	return spec, nil
}

// drafted is a draft's text of a file of a specification after the edit, the default branch's where the
// draft leaves it.
func drafted(d nodes.SpecDraft, main jigformat.SpecFiles, name string) []byte {
	for _, f := range d.Files {
		if path.Base(f.Path) == name {
			return []byte(f.After)
		}
	}
	return []byte(specFiles(main)[name])
}

// guardSpec keeps Jig's format and progress in what a draft would make of the specification main, and
// every item that a set of roadmap edits still holds: that set filed tasks which only its items name.
func (l *Leader) guardSpec(ctx context.Context, p nodes.Project, main jigformat.SpecFiles, d nodes.SpecDraft) error {
	after := drafted(d, main, roadmapFileName)
	if err := jigformat.SpecEditRefused(drafted(d, main, specFileName), main.Roadmap, after); err != nil {
		return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	sets, _, err := l.heldSets(ctx, p, []jigformat.SpecFiles{main})
	if err != nil {
		return err
	}
	now, then := jigformat.ParseRoadmap(main.Roadmap), jigformat.ParseRoadmap(after)
	// stands reports an item with the text and phase the set recorded.
	stands := func(r *jigformat.Roadmap, e nodes.RoadmapEdit) bool {
		item, phase, ok := r.Find(e.Handle)
		return ok && item.Text == e.Text && phase == e.Phase
	}
	for _, s := range sets {
		for _, e := range s.Edits {
			if e.Spec == d.ID && stands(now, e) && !stands(then, e) {
				return fmt.Errorf("%w: a roadmap set that is not done with holds the item %q: merge or close its pull request first",
					nodes.ErrRefused, e.Text)
			}
		}
	}
	return nil
}

// compare names the files of a draft that are no longer as it was made on them, and says whether
// every one is as it would make it.
func compare(d nodes.SpecDraft, main jigformat.SpecFiles) (moved []string, already bool) {
	now := specFiles(main)
	already = true
	for _, f := range d.Files {
		text := now[path.Base(f.Path)]
		already = already && text == f.After
		if text != f.Before {
			moved = append(moved, f.Path)
		}
	}
	return moved, already
}

// SpecStanding compares a draft with the default branch for a person to see before they press. It
// records and sends nothing.
func (l *Leader) SpecStanding(ctx context.Context, project string, d nodes.SpecDraft) (nodes.SpecStanding, error) {
	var out nodes.SpecStanding
	if l.Publisher == nil {
		return out, errNoSpecEdits
	}
	forge, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	c, stale, why, err := l.lastMain(ctx, forge, project)
	if err != nil {
		return out, err
	}
	// What the checkout knows may be older than what the draft was made on, so it says nothing.
	if stale {
		out.Stale = why
		return out, nil
	}
	files, err := l.Engine.Source.Specs(ctx, c.project.Path, c.base)
	if err != nil {
		return out, err
	}
	main, ok := specOf(files, d.ID)
	if !ok {
		out.Moved = d.Paths()
		return out, nil
	}
	out.Moved, out.Already = compare(d, main)
	if out.Blocked, err = l.blocked(forge, c.project, c.to, main, c.base); err != nil {
		out.Blocked = err.Error()
	}
	return out, nil
}

func (l *Leader) specSets(ctx context.Context, project string) (out []nodes.FileChange, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(project, nodes.SpecEdits)
		return err
	})
	return out, err
}

// SendSpec sends a draft that a person pressed, when every file of it is still as it was made on. A
// nodes.SpecMovedError or nodes.SpecSentError says that this draft is done with.
func (l *Leader) SendSpec(ctx context.Context, project string, d nodes.SpecDraft) (nodes.FileChange, error) {
	var none nodes.FileChange
	if l.Publisher == nil {
		return none, errNoSpecEdits
	}
	// Under the lock of the roadmap sets, so that a send of the one kind reads what the other left.
	defer l.sendingFor(project)()
	// Before the default branch is read: a set merged from here on is not in what is read.
	since := l.Engine.Now()
	read, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	c, err := l.teamBase(read, project)
	if err != nil {
		return none, err
	}
	root := c.project.Path
	if c, err = l.ruledSet(read, c); err != nil {
		return none, err
	}
	files, err := l.Engine.Source.Specs(read, root, c.base)
	if err != nil {
		return none, err
	}
	main, ok := specOf(files, d.ID)
	if !ok {
		return none, &nodes.SpecMovedError{Files: d.Paths()}
	}
	why, err := l.blocked(read, c.project, c.to, main, c.base)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if why != "" {
		return none, fmt.Errorf("%w: %s", nodes.ErrRefused, why)
	}
	sets, err := l.specSets(ctx, project)
	if err != nil {
		return none, err
	}
	// One under way first: it may be this very draft's, and whether it was sent is not known yet.
	if slices.ContainsFunc(sets, func(s nodes.FileChange) bool { return s.State.UnderWay() }) {
		return none, fmt.Errorf("%w: the last edit of a specification is still under way: wait until it is merged or left open", nodes.ErrRefused)
	}
	moved, already := compare(d, main)
	if already || len(moved) > 0 {
		return none, &nodes.SpecMovedError{Files: moved, Already: already}
	}
	if err := l.sentAlready(read, c.project, d, sets); err != nil {
		return none, err
	}
	if err := l.guardSpec(read, c.project, main, d); err != nil {
		return none, err
	}

	id := uuid.NewV7().String()
	branch, err := c.team.Branch("spec-" + id[len(id)-8:])
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	out := nodes.FileChange{ID: id, Project: project, Kind: nodes.SpecEdits, Branch: branch, Base: c.base,
		BaseBranch: c.baseBranch, Level: c.to, At: since.UTC().Truncate(time.Second), State: nodes.ChangeSending}
	for _, f := range d.Files {
		out.Files = append(out.Files, nodes.WrittenFile{Path: f.Path, Before: []byte(f.Before), After: []byte(f.After)})
	}
	if out.Commit, err = l.Publisher.Build(ctx, root, specCommit(out)); err != nil {
		return none, err
	}
	if err := l.Engine.RecordFileChange(ctx, out, nodes.Anew{Since: since}); err != nil {
		return none, err
	}
	return out, nil
}

// sentAlready refuses a draft whose files an earlier set of the specification sends already: one that
// is not merged and whose pull request is not closed nor its branch gone. So a press after a crash, or
// after a set that ended opened, yields no second pull request.
func (l *Leader) sentAlready(ctx context.Context, p nodes.Project, d nodes.SpecDraft, sets []nodes.FileChange) error {
	var same []nodes.FileChange
	for _, s := range sets {
		if s.State == nodes.ChangeMerged || s.SpecID() != d.ID || len(s.Files) != len(d.Files) {
			continue
		}
		if !slices.ContainsFunc(d.Files, func(f nodes.DraftFile) bool {
			return !slices.ContainsFunc(s.Files, func(w nodes.WrittenFile) bool { return w.Path == f.Path && string(w.After) == f.After })
		}) {
			same = append(same, s)
		}
	}
	if len(same) > len(l.released(ctx, p, same)) {
		return &nodes.SpecSentError{Spec: d.ID}
	}
	return nil
}

// draftOf is the draft a recorded set was sent from.
func draftOf(c nodes.FileChange) nodes.SpecDraft {
	d := nodes.SpecDraft{ID: c.SpecID(), Commit: c.Base}
	for _, f := range c.Files {
		d.Files = append(d.Files, nodes.DraftFile{Path: f.Path, Before: string(f.Before), After: string(f.After)})
	}
	return d
}

// unseenSpec is unseen for an edit of a specification: each file has to be as the person saw it, or as
// they were to make it.
func (l *Leader) unseenSpec(ctx context.Context, p nodes.Project, c nodes.FileChange, tip string) (reason string, later bool) {
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	const left = ", so it was not merged"
	files, err := l.Engine.Source.Specs(ctx, p.Path, tip)
	if err != nil {
		return unread(err)
	}
	d := draftOf(c)
	main, ok := specOf(files, d.ID)
	if !ok {
		return "the specification " + d.ID + " is not on the default branch any more" + left, false
	}
	if _, already := compare(d, main); already {
		// Somebody merged it since the last look.
		return "", true
	}
	why, err := l.blocked(ctx, p, reach.Merge, main, tip)
	if err != nil {
		return unread(err)
	}
	if why != "" {
		return why + left, false
	}
	now := specFiles(main)
	var moved []string
	for _, f := range d.Files {
		if text := now[path.Base(f.Path)]; text != f.Before && text != f.After {
			moved = append(moved, path.Base(f.Path))
		}
	}
	if len(moved) > 0 {
		return "changed on the default branch since you saw it" + left + ": " + strings.Join(moved, ", "), false
	}
	if err := l.guardSpec(ctx, p, main, d); err != nil {
		return strings.TrimPrefix(err.Error(), nodes.ErrRefused.Error()+": ") + left, false
	}
	return l.unruled(ctx, p, c, tip)
}

// specTitle says what a set does. It holds no text of the specification, and an id that is not plain
// is left out, so that it closes no issue and calls nobody.
func specTitle(c nodes.FileChange) string {
	if id := c.SpecID(); plainID.MatchString(id) {
		return "Edit the specification " + id
	}
	return "Edit a specification"
}

// specText is the title and the body of the pull request, from what is recorded alone. Committed text
// can name people or close issues, so neither the specification's text nor the agent's reason is there.
func specText(c nodes.FileChange) (title, body string) {
	paths := make([]string, len(c.Files))
	for i, f := range c.Files {
		paths[i] = f.Path
	}
	return specTitle(c), "This changes " + strings.Join(paths, ", ") + " and no other file.\n"
}

func specCommit(c nodes.FileChange) nodes.Commit {
	out := nodes.Commit{Parent: c.Base, Message: specTitle(c) + "\n", At: c.At}
	for _, f := range c.Files {
		out.Files = append(out.Files, nodes.FileEdit{Path: f.Path, Had: true, Before: f.Before, After: f.After})
	}
	return out
}
