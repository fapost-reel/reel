package knowledge

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// What a stage that writes knowledge may change, and what the program writes in the agent's place:
// Jig's skill had the agent run the decisions and the check itself.

// Replacement is a decision replaced by another one, by their ids.
type Replacement struct{ Old, New string }

// Settled is what becomes of the knowledge a stage wrote.
type Settled struct {
	// Edits are what the program writes over the stage's documents, none when something is refused.
	Edits Edits
	// Refused are the reasons the stage is run again, one each.
	Refused []string
	// Reviewed are the documents stamped with the day.
	Reviewed []string
	// Superseded are the replacements written, Proposed those that wait for a person's yes.
	Superseded, Proposed []Replacement
	// Sources are sentences on the linked files a person has to look at.
	Sources []string
}

type settling struct {
	before, after Base
	// work is what the stage wrote, with what the program writes over it.
	work Base
	// was are the documents before the stage, now those of the same id after it.
	was map[string]document
	now map[string]document
	out Settled
}

func (s *settling) refuse(format string, args ...any) {
	s.out.Refused = append(s.out.Refused, fmt.Sprintf(format, args...))
}

// Settle judges the knowledge after a stage against what it was before, and works out what the
// program writes into it: the replacements named, and the day on each document that was changed.
func Settle(before, after Base, named []Replacement, day string, requireFrontmatter bool) Settled {
	if len(before.Docs) == 0 {
		return Settled{}
	}
	s := &settling{before: before, after: after, work: after, was: map[string]document{}, now: map[string]document{}}
	s.work.Docs = maps.Clone(after.Docs)
	if s.work.Docs == nil {
		s.work.Docs = map[string][]byte{}
	}
	s.match()
	pairs := s.pairs(named)
	s.guard(pairs)
	s.replace(pairs)
	s.stamp(day)
	s.judge(requireFrontmatter)
	s.sources()
	if len(s.out.Refused) == 0 {
		for p, content := range s.work.Docs {
			if !bytes.Equal(content, after.Docs[p]) {
				if s.out.Edits == nil {
					s.out.Edits = Edits{}
				}
				s.out.Edits[p] = content
			}
		}
	}
	return s.out
}

// match finds each document again: at its path under its id, or else by its id.
func (s *settling) match() {
	later := map[string]document{}
	for _, d := range closed(s.after) {
		if id := d.get("id"); id != "" && later[id].path == "" {
			later[id] = d
		}
	}
	for _, d := range closed(s.before) {
		id := d.get("id")
		if id == "" || s.was[id].path != "" {
			continue
		}
		s.was[id] = d
		if same := load(s.after, d.path); same.closed && same.get("id") == id {
			s.now[id] = same
		} else if moved, ok := later[id]; ok {
			s.now[id] = moved
		}
	}
}

// pairs are the replacements the report names and those the stage wrote into "supersedes".
func (s *settling) pairs(named []Replacement) []Replacement {
	var out []Replacement
	add := func(r Replacement) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	for _, r := range named {
		add(r)
	}
	for _, d := range closed(s.after) {
		if id, old := d.get("id"), d.get("supersedes"); id != "" && old != "" && s.was[id].get("supersedes") == "" {
			add(Replacement{old, id})
		}
	}
	return out
}

// read is a field of a document as stages have it, which YAML reads, or else as the check and the
// decisions do, by lines: what one of the readers misses still counts.
func read(b Base, d document, key string) string {
	f, _, _ := b.frontmatter(d.path)
	return cmp.Or(f.get(key), d.get(key))
}

// guard refuses what only the program or a person may change, and puts back the status of a
// document a replacement retires, so that the replacement itself writes it.
func (s *settling) guard(pairs []Replacement) {
	retired := func(id string) bool {
		return slices.ContainsFunc(pairs, func(r Replacement) bool {
			next, err := byID(s.after, r.New)
			return r.Old == id && err == nil && next.get("status") != "proposed"
		})
	}
	known := map[string]bool{}
	for _, old := range closed(s.before) {
		id, status := old.get("id"), read(s.before, old, "status")
		now, ok := s.counterpart(old)
		if !ok {
			guards := inForce(status) && (old.get("type") == "adr" || read(s.before, old, "source") != "")
			if guards || status == "proposed" {
				s.refuse("%s: the document %s was removed or given another id; only a person removes it, so put it back", old.path, cmp.Or(id, old.path))
			}
			continue
		}
		known[now.path] = true
		if is := read(s.after, now, "status"); is != status {
			named := slices.ContainsFunc(pairs, func(r Replacement) bool { return r.Old == id })
			switch {
			// A second holder of an id is not the document a replacement retires.
			case is == "superseded" && inForce(status) && s.was[id].path == old.path && retired(id):
				if err := s.work.edit(now.path, "status", status); err != nil {
					s.refuse("%s: the status cannot be written, put %q back", now.path, status)
				}
			// The line it asks for has to name this document.
			case is == "superseded" && inForce(status) && !named && s.was[id].path == old.path:
				s.refuse("%s: status was %q and is now %q with no replacement that names it: add the line \"- %s | <new-id>\" under \"## Supersedes\" in the report, or put the status back",
					now.path, status, is, id)
			default:
				s.refuse("%s: status was %q and is now %q; a person changes it, so put it back", now.path, status, is)
			}
		}
		if was := old.get("supersedes"); was != "" && now.get("supersedes") != was {
			s.refuse("%s: supersedes was %q; put it back", now.path, was)
		}
		s.guardSource(old, now)
	}
	for _, d := range closed(s.after) {
		if !known[d.path] && read(s.after, d, "source") != "" && read(s.after, d, "status") != "proposed" {
			s.refuse("%s: a new document that links a source is a proposal: give it status: proposed", d.path)
		}
	}
}

// counterpart is what a document of before became: found by its id, or at its path where it has none
// of its own. One that lost its front matter comes back empty.
func (s *settling) counterpart(d document) (document, bool) {
	if id := d.get("id"); id != "" && s.was[id].path == d.path {
		now, ok := s.now[id]
		return now, ok
	}
	now := load(s.after, d.path)
	if !now.closed {
		now = document{path: d.path}
	}
	_, ok := s.after.Docs[d.path]
	return now, ok
}

// taken reports a linked file that the change took away.
func (s *settling) taken(source string) bool {
	p := path.Clean(source)
	return s.before.Tree[p].Regular && !s.work.Tree[p].Regular
}

// guardSource keeps the link of a stub as a person approved it. It may only follow a file the
// change took away.
func (s *settling) guardSource(old, now document) {
	was, is := read(s.before, old, "source"), read(s.after, now, "source")
	if was == "" && is == "" {
		return
	}
	for _, key := range []string{"source_hash", "reviewed_at"} {
		if old.get(key) != now.get(key) {
			s.refuse("%s: %s of a document with a source records a person's approval; put it back", now.path, key)
		}
	}
	if was != is && (was == "" || !s.taken(was) || is == "") {
		s.refuse("%s: source was %q; put it back", now.path, was)
	}
}

func (b Base) edit(p, key, value string) error {
	e := Edits{}
	if err := e.set(b, p, key, value, "knowledge: could not write: "+p); err != nil {
		return err
	}
	b.Docs[p] = e[p]
	return nil
}

// replace writes each replacement as Jig's "knowledge supersede" does.
func (s *settling) replace(pairs []Replacement) {
	for _, r := range pairs {
		next, err := byID(s.work, r.New)
		if err != nil {
			s.refuse("%s", err)
			continue
		}
		if _, stood := s.was[r.New]; stood && r.Old != r.New {
			s.refuse("%s stood before this task; a decision is replaced by a new document", r.New)
			continue
		}
		// A proposal replaces nothing until a person accepts it.
		if next.get("status") == "proposed" && r.Old != r.New {
			if old, err := byID(s.work, r.Old); err != nil {
				s.refuse("%s", err)
			} else if !inForce(old.get("status")) {
				s.refuse("%s: %s stays in force until a person accepts %s", old.path, r.Old, r.New)
			} else {
				s.out.Proposed = append(s.out.Proposed, r)
			}
			continue
		}
		// What the stage wrote itself does not make it "already superseding".
		scratch := s.work
		scratch.Docs = maps.Clone(s.work.Docs)
		if load(s.after, next.path).get("supersedes") == r.Old && next.get("supersedes") == r.Old {
			if err := scratch.edit(next.path, "supersedes", ""); err != nil {
				s.refuse("%s", err)
				continue
			}
		}
		edits, err := Supersede(scratch, r.Old, r.New)
		if err != nil {
			s.refuse("%s", err)
			continue
		}
		old, _ := byID(s.work, r.Old)
		s.work.Docs[old.path] = edits[old.path]
		if next.get("supersedes") != r.Old {
			s.work.Docs[next.path] = edits[next.path]
		}
		s.out.Superseded = append(s.out.Superseded, r)
	}
}

// stamp marks each document the stage changed as reconciled with the code on the day. A stub is
// never stamped: its date and hash are a person's approval.
func (s *settling) stamp(day string) {
	// What the stage itself changed, the status put back for a replacement aside.
	changed := map[string]bool{}
	for _, d := range closed(s.after) {
		content := s.after.Docs[d.path]
		if was := s.before.Docs[d.path]; bytes.Equal(content, was) {
			continue
		} else if slices.ContainsFunc(s.out.Superseded, func(r Replacement) bool { return r.Old == d.get("id") }) {
			restored := s.after
			restored.Docs = maps.Clone(s.after.Docs)
			if restored.edit(d.path, "status", s.was[d.get("id")].get("status")) == nil && bytes.Equal(restored.Docs[d.path], was) {
				continue
			}
		}
		changed[d.path] = true
	}
	for _, p := range slices.Sorted(maps.Keys(changed)) {
		now := load(s.work, p)
		if read(s.work, now, "source") != "" {
			continue
		}
		if err := s.work.edit(p, "reviewed_at", day); err != nil {
			// One the base could not be stamped either is left as it is: the agent may not mend it.
			old, had := s.was[now.get("id")]
			if !had {
				old = load(s.before, p)
			}
			if _, kept := s.before.Docs[old.path]; !kept || (Edits{}).set(s.before, old.path, "reviewed_at", day, p) == nil {
				s.refuse("%s: reviewed_at cannot be written", p)
			}
			continue
		}
		s.out.Reviewed = append(s.out.Reviewed, p)
	}
}

var lineNumber = regexp.MustCompile(`line \d+`)

// arisen are the failures of now that before did not have. Each is counted, so a fault that was
// there once and is there twice arose once; where it stands in its file is no part of it.
func arisen(before, now []Finding) []Finding {
	key := func(f Finding) string { return lineNumber.ReplaceAllString(f.Path+": "+f.Message, "line N") }
	old := map[string]int{}
	for _, f := range before {
		old[key(f)]++
	}
	var out []Finding
	for _, f := range now {
		if f.Level != Failure {
			continue
		}
		if k := key(f); old[k] > 0 {
			old[k]--
			continue
		}
		out = append(out, f)
	}
	return out
}

// judge refuses what the stage, or the change before it, broke. What was broken already holds no
// stage back.
func (s *settling) judge(requireFrontmatter bool) {
	old := Check(s.before, requireFrontmatter)
	for i, f := range old {
		// A fault of a document that was renamed is looked for where it is now.
		if id := load(s.before, f.Path).get("id"); id != "" && s.was[id].path == f.Path && s.now[id].path != "" {
			old[i].Path = s.now[id].path
		}
	}
	for _, f := range arisen(old, Check(s.work, requireFrontmatter)) {
		// A person decides where a stub leads whose source the change took away.
		if strings.HasPrefix(f.Message, "source is missing") && s.taken(read(s.work, load(s.work, f.Path), "source")) {
			continue
		}
		s.refuse("%s: %s", f.Path, f.Message)
	}
	// Such a stub is left out of what is tried, or its missing source would refuse the stage here.
	tried := s.work
	tried.Docs = maps.Clone(s.work.Docs)
	for _, d := range closed(s.work) {
		if source := read(s.work, d, "source"); source != "" && s.taken(source) {
			_ = tried.edit(d.path, "source", "")
		}
	}
	if _, err := Resolve(tried, Selectors{}); err != nil {
		words, _, _ := strings.Cut(err.Error(), "; run: ")
		said := strings.Contains(words, "requires") && slices.ContainsFunc(s.out.Refused, func(r string) bool { return strings.Contains(r, ": requires ") })
		if _, before := Resolve(s.before, Selectors{}); before == nil && !said {
			s.refuse("%s", words)
		}
	}
}

// sources names each linked file that changed and waits for a person, as Jig's "knowledge changed
// --to-review" does, and accounts for every link a document had before the stage or has after it.
func (s *settling) sources() {
	paired := map[string]bool{}
	for _, d := range closed(s.before) {
		now, ok := s.counterpart(d)
		if ok {
			paired[now.path] = true
		}
		s.source(d, load(s.work, now.path))
	}
	for _, d := range closed(s.work) {
		if !paired[d.path] {
			s.source(document{}, d)
		}
	}
}

// source writes the line of one document, whose side before or after the stage may be empty.
func (s *settling) source(old, now document) {
	// A side without a document reads as empty.
	status, link := read(s.work, now, "status"), read(s.work, now, "source")
	linked := func(source, status string) string {
		if source != "" && (status == "proposed" || inForce(status)) {
			return path.Clean(source)
		}
		return ""
	}
	was, is := linked(read(s.before, old, "source"), read(s.before, old, "status")), linked(link, status)
	// A document that was retired or lost its link still answers for the one it had.
	if was == "" && is == "" {
		return
	}
	if was != "" && link != "" {
		is = path.Clean(link)
	}
	changed := func(p string) bool { return p != "" && s.before.Tree[p] != s.after.Tree[p] }
	if !changed(was) && !changed(is) && (was == is || was == "") {
		return
	}
	// The approval of a stub in force still holds, which the decisions read by lines.
	if inForce(status) && is != "" && is == path.Clean(now.get("source")) && s.work.sourceState(now) == "ok" {
		return
	}
	file := was
	if was == "" || !changed(was) && changed(is) {
		file = is
	}
	_, had := s.before.Tree[file]
	_, has := s.after.Tree[file]
	word := "unchanged"
	switch {
	case !had && has:
		word = "created"
	case had && !has:
		word = "deleted"
	case changed(file):
		word = "modified"
	}
	note := ""
	if was != "" && is != "" && was != is {
		note = fmt.Sprintf(", which linked %s and now links %s", was, is)
	}
	if now.get("type") == "adr" || old.get("type") == "adr" {
		note += ", a decision record"
	}
	if is != "" && inForce(status) && s.taken(is) {
		note += "; the next run cannot read this document until its link is mended or it is rejected"
	}
	s.out.Sources = append(s.out.Sources, fmt.Sprintf("Changed linked source, needs your review: %s (%s), linked by %s%s",
		file, word, cmp.Or(now.get("id"), old.get("id"), now.path, old.path), note))
}
