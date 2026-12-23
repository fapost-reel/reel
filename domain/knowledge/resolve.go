package knowledge

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
)

// Selectors say what a stage is about.
type Selectors struct {
	Stage                       string
	Files, Domains, Topics, IDs []string
	// All lifts the status rule.
	All bool
}

// Context is what a stage is to be given.
type Context struct {
	Global   []string
	Required []Row
	Catalog  []Entry
	// Warnings name the documents that were read line by line, since YAML refuses them. A stage
	// agent reads them, so they give no order, as Jig's own do.
	Warnings []string
}

// Row is a required document: the path that is read, which for a stub is its source, the
// document that was chosen, and why.
type Row struct{ Path, Doc, Reason string }

// Entry is a document on offer.
type Entry struct{ Path, Doc, ID, Summary string }

// fields are what the choice of documents reads of a front matter.
type fields struct {
	scalars map[string]string
	lists   map[string][]string
}

func (f fields) get(key string) string { return f.scalars[key] }

// list is the items of a list, without the empty ones.
func (f fields) list(key string) []string {
	return slices.DeleteFunc(slices.Clone(f.lists[key]), func(s string) bool { return s == "" })
}

// frontmatter reads a document by YAML, and line by line when YAML refuses it. ok is false for a
// file without front matter. fault is why the document was not read as YAML.
func (b Base) frontmatter(path string) (f fields, ok bool, fault *Fault) {
	block, opened, closed := scanBlock(b.Docs[path])
	if !closed {
		if opened {
			fault = &Fault{Line: 1, Reason: "the frontmatter is never closed"}
		}
		return f, false, fault
	}
	if b.YAML != nil {
		read := b.YAML([]byte(block))
		if len(read.Refused) == 0 {
			return fields{read.Scalars, read.Lists}, true, nil
		}
		fault = &read.Refused[0]
	}
	f = fields{map[string]string{}, map[string][]string{}}
	for _, key := range []string{"id", "type", "status", "load", "source", "summary"} {
		f.scalars[key] = getScalar(block, key)
	}
	for _, key := range []string{"paths", "domains", "topics", "stages", "requires"} {
		f.lists[key] = getList(block, key)
	}
	return f, true, fault
}

func (f Fault) String() string {
	if f.Line == 0 {
		return f.Reason
	}
	return fmt.Sprintf("line %d: %s", f.Line, f.Reason)
}

type chosen struct {
	path string
	fields
}

// reason is why a document's body is required, "" when it is not. A matched document is not
// chosen by a domain alone, which puts it on offer, and "load: stage" by the stage alone.
func (d chosen) reason(s Selectors) string {
	load := cmp.Or(d.get("load"), "matched")
	stages := d.list("stages")
	if load == "stage" {
		if s.Stage != "" && slices.Contains(stages, s.Stage) {
			return "load: stage; stage: " + s.Stage
		}
		return ""
	}
	if load == "always" {
		return "load: always"
	}
	// first names the first of the document's values that the selectors hold.
	first := func(key string, have []string) string {
		for _, v := range d.list(key) {
			if slices.Contains(have, v) {
				return key + ": " + v
			}
		}
		return ""
	}
	byPaths := func() string {
		for _, glob := range d.list("paths") {
			if matchesAny(glob, s.Files) {
				return "paths: " + glob
			}
		}
		return ""
	}
	if load == "domain" {
		return cmp.Or(first("domains", s.Domains), byPaths())
	}
	if r := cmp.Or(byPaths(), first("topics", s.Topics)); r != "" {
		return r
	}
	if s.Stage != "" && load == "matched" && slices.Contains(stages, s.Stage) {
		for _, v := range d.list("domains") {
			if slices.Contains(s.Domains, v) {
				return "stage: " + s.Stage + "; domain: " + v
			}
		}
	}
	return ""
}

// Linked are the files that documents link and that may be read, by their path in Tree.
func (b Base) Linked() []string {
	var out []string
	for _, p := range documents(b) {
		f, ok, _ := b.frontmatter(p)
		if source := f.get("source"); ok && source != "" && b.sourceReadable(source) {
			out = append(out, path.Clean(source))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Resolve chooses the documents of a stage as Jig's "context resolve --catalog" does. A project
// without any knowledge is given nothing; one with some needs all three global documents.
func Resolve(b Base, s Selectors) (Context, error) {
	var c Context
	if len(b.Docs) == 0 {
		return c, nil
	}
	for _, global := range globals {
		if _, ok := b.Docs[global]; !ok {
			return Context{}, refusal("context: missing or unreadable mandatory global: " + global + "; restore project knowledge")
		}
	}
	c.Global = slices.Clone(globals)

	var active []chosen
	docs := map[string]chosen{}
	ids := map[string]string{}
	for _, path := range documents(b) {
		f, ok, fault := b.frontmatter(path)
		if fault != nil {
			c.Warnings = append(c.Warnings, fmt.Sprintf("%s: invalid frontmatter, %s; a field may be missing or wrong", path, fault))
		}
		if !ok || !s.All && !inForce(f.get("status")) {
			continue
		}
		d := chosen{path, f}
		active = append(active, d)
		docs[path] = d
		if id := d.get("id"); id != "" && ids[id] == "" {
			ids[id] = path
		}
	}

	required := map[string]bool{}
	var rows []Row
	require := func(path, reason string) {
		if !required[path] {
			required[path] = true
			rows = append(rows, Row{Path: path, Doc: path, Reason: reason})
		}
	}
	for _, d := range active {
		if r := d.reason(s); r != "" {
			require(d.path, r)
		}
	}
	for _, id := range s.IDs {
		path, ok := ids[id]
		if !ok {
			return Context{}, refusal("context: no active document with id: " + id)
		}
		require(path, "id: "+id)
	}
	// The closure of "requires". It reaches what it added itself, and a cycle adds nothing new.
	for i := 0; i < len(rows); i++ {
		d := docs[rows[i].Doc]
		for _, need := range d.list("requires") {
			path, ok := ids[need]
			if !ok {
				return Context{}, refusal(fmt.Sprintf("context: %s requires unknown or inactive document: %s; run: jig knowledge check", d.path, need))
			}
			require(path, "requires: "+d.get("id"))
		}
	}
	slices.SortFunc(rows, func(x, y Row) int { return strings.Compare(x.Path+"\t"+x.Reason, y.Path+"\t"+y.Reason) })
	for i, r := range rows {
		d := docs[r.Doc]
		source := d.get("source")
		if source == "" {
			continue
		}
		if !b.sourceReadable(source) {
			return Context{}, refusal(fmt.Sprintf("context: %s is selected but its source %s is missing; fix the link or reject the stub", r.Doc, source))
		}
		rows[i].Path, rows[i].Reason = source, r.Reason+"; linked by "+d.get("id")
	}
	c.Required = rows
	c.Catalog = b.catalog(s, active, required)
	return c, nil
}

// catalog is the documents on offer: not required, and of an entered domain or of the whole
// project, which is one with neither domains nor paths.
func (b Base) catalog(s Selectors, active []chosen, required map[string]bool) []Entry {
	type line struct{ text, doc string }
	var lines []line
	for _, d := range active {
		if required[d.path] || d.get("load") == "stage" {
			continue
		}
		domains := d.list("domains")
		if len(domains) == 0 && len(d.list("paths")) > 0 {
			continue
		}
		if len(domains) > 0 && !slices.ContainsFunc(domains, func(v string) bool { return slices.Contains(s.Domains, v) }) {
			continue
		}
		path, summary := b.shown(d)
		lines = append(lines, line{path + "\t" + d.get("id") + "\t" + summary, d.path})
	}
	slices.SortFunc(lines, func(x, y line) int { return strings.Compare(x.text, y.text) })
	var out []Entry
	for _, l := range lines {
		// Jig reads the line back with a run of tabs for one, so a document without an id shows
		// its summary in the id's place.
		path, rest := tabField(strings.TrimLeft(l.text, "\t"))
		id, rest := tabField(rest)
		out = append(out, Entry{Path: path, Doc: l.doc, ID: id, Summary: strings.TrimRight(rest, "\t")})
	}
	return out
}

func tabField(s string) (field, rest string) {
	field, rest, _ = strings.Cut(s, "\t")
	return field, strings.TrimLeft(rest, "\t")
}

// shown is the path and the summary a document is named by in a list: a stub by its source.
func (b Base) shown(d chosen) (path, summary string) {
	path, summary = d.path, cmp.Or(d.get("summary"), "(no summary)")
	if source := d.get("source"); source != "" {
		if !b.sourceReadable(source) {
			return path, "missing source: " + source
		}
		path = source
	}
	return path, summary
}
