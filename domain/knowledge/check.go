package knowledge

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Level is how bad a finding is.
type Level string

const (
	Failure Level = "FAIL"
	Warning Level = "WARN"
)

// Finding is what is wrong with a document.
type Finding struct {
	Level         Level
	Path, Message string
}

var (
	idForm   = regexp.MustCompile(`^[a-z0-9-]+$`)
	keyForm  = regexp.MustCompile(`^[a-z_]*$`)
	datedADR = regexp.MustCompile(`(?s)^[0-9]{8}-.*\.md$`)
	oldADR   = regexp.MustCompile(`(?s)^[0-9]{4}-.*\.md$`)
	dayForm  = regexp.MustCompile(`^[0-9]{4}(0[1-9]|1[0-2])(0[1-9]|[12][0-9]|3[01])$`)
	linkForm = regexp.MustCompile(`\]\([^)]+\)`)

	// The stages of Jig, and those of them that some skill of it reads knowledge at. The files
	// stay in Jig's format, so Jig has to accept them.
	jigStages = []string{"analyze", "discover", "specify", "alternatives", "design", "plan", "implement", "review",
		"architecture-review", "verify", "consolidate"}
	resolvingStages = []string{"discover", "analyze", "implement", "review", "architecture-review", "verify", "consolidate"}
)

type check struct {
	b        Base
	folders  map[string]bool
	findings []Finding
	// ids are those met so far, allIDs every one any document declares.
	ids, allIDs, adrNumbers map[string]bool
	sources                 map[string]string
}

func (c *check) fail(path, format string, args ...any) {
	c.findings = append(c.findings, Finding{Failure, path, fmt.Sprintf(format, args...)})
}

func (c *check) warn(path, format string, args ...any) {
	c.findings = append(c.findings, Finding{Warning, path, fmt.Sprintf(format, args...)})
}

// Check judges every document of .ai/knowledge by the rules of Jig's "knowledge check".
// requireFrontmatter is the project's knowledge.require_frontmatter, true by Jig's default.
func Check(b Base, requireFrontmatter bool) []Finding {
	c := &check{b: b, folders: map[string]bool{".": true}, ids: map[string]bool{}, allIDs: map[string]bool{},
		adrNumbers: map[string]bool{}, sources: map[string]string{}}
	for p := range b.Tree {
		for dir := path.Dir(p); !c.folders[dir]; dir = path.Dir(dir) {
			c.folders[dir] = true
		}
	}
	all := slices.Sorted(maps.Keys(b.Docs))

	// Every declared id first, so that "supersedes" may name a later document.
	var declared []document
	superseding := map[string]bool{}
	for _, p := range all {
		if d := load(b, p); !slices.Contains(globals, p) && d.closed && d.get("id") != "" {
			declared = append(declared, d)
			c.allIDs[d.get("id")] = true
			superseding[d.get("supersedes")] = true
		}
	}
	for _, p := range all {
		c.document(load(b, p), requireFrontmatter)
	}
	c.requires(declared)
	for _, d := range declared {
		if d.get("status") == "superseded" && !superseding[d.get("id")] {
			c.warn(d.path, "status superseded but no document names it in supersedes (jig knowledge supersede %s --by <new-id>)", d.get("id"))
		}
	}
	return c.findings
}

func (c *check) document(d document, requireFrontmatter bool) {
	// The link of a stub that hands nobody its source may lead nowhere.
	skip := ""
	if d.closed {
		if source, status := d.get("source"), d.get("status"); source != "" && status != "proposed" && !inForce(status) {
			skip = "../../../" + source
		}
	}
	switch {
	case slices.Contains(globals, d.path):
	case d.closed:
		c.yaml(d, c.nestedMappings(d))
		c.fields(d)
	case requireFrontmatter:
		c.fail(d.path, "missing frontmatter")
	default:
		c.warn(d.path, "missing frontmatter")
	}
	c.links(d, skip)
}

// nestedMappings fails a scalar the line reader accepts and YAML reads as a mapping, and returns
// the lines of the file it named.
func (c *check) nestedMappings(d document) map[int]bool {
	named := map[int]bool{}
	for i, line := range strings.Split(d.block, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '#' {
			continue
		}
		_, value, ok := strings.Cut(line, ": ")
		key, _, _ := strings.Cut(line, ":")
		if !ok || !keyForm.MatchString(key) || strings.HasPrefix(value, "[") {
			continue
		}
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			continue
		}
		if strings.Contains(value, ": ") || strings.HasSuffix(value, ":") {
			c.fail(d.path, "unquoted '%s' reads as a nested mapping in YAML; quote it", key)
			named[i+2] = true // the block starts on the second line
		}
	}
	return named
}

// yaml fails every fault YAML finds. The lines just named are read as if they were mended: YAML
// loses its way after one and would hide the faults below it.
func (c *check) yaml(d document, named map[int]bool) {
	if c.b.YAML == nil {
		return
	}
	lines := strings.Split(string(c.b.Docs[d.path]), "\n")
	for i, line := range lines {
		if named[i+1] {
			key, _, _ := strings.Cut(line, ":")
			lines[i] = key + ": mended"
		}
	}
	block, _, _ := scanBlock([]byte(strings.Join(lines, "\n")))
	read := c.b.YAML([]byte(block))
	for _, f := range read.Refused {
		c.fail(d.path, "invalid frontmatter, %s; a field may be missing or wrong: fix it, or quote the value if it is plain text", f)
	}
	for _, f := range read.Unquoted {
		c.fail(d.path, "invalid frontmatter, %s; quote the value", f)
	}
}

// fields judges the values of a front matter.
func (c *check) fields(d document) {
	p, id, kind, status, source := d.path, d.get("id"), d.get("type"), d.get("status"), d.get("source")
	switch {
	case !idForm.MatchString(id):
		c.fail(p, "missing or invalid id")
	case c.ids[id]:
		c.fail(p, "duplicate id: %s", id)
	default:
		c.ids[id] = true
	}
	if !slices.Contains([]string{"feature", "adr", "convention", "domain", "glossary", "rule"}, kind) {
		c.fail(p, "missing or invalid type")
	}
	var allowed []string
	switch kind {
	case "adr":
		allowed = []string{"proposed", "accepted", "superseded", "deprecated", "rejected"}
	case "feature", "convention", "domain", "glossary", "rule":
		allowed = []string{"proposed", "active", "deprecated", "superseded", "rejected"}
	default:
		allowed = []string{"proposed", "active", "deprecated", "superseded", "accepted", "rejected"}
	}
	if !slices.Contains(allowed, status) {
		c.fail(p, "missing or invalid status")
	}
	if strings.HasPrefix(p, ".ai/knowledge/adr/") {
		c.adrName(d, source)
		if kind == "feature" || kind == "convention" {
			c.fail(p, "document under adr/ must have type: adr")
		}
	}
	if kind == "adr" && source == "" && !day.MatchString(d.get("date")) {
		c.fail(p, "missing or invalid date")
	}
	if reviewed := d.get("reviewed_at"); reviewed != "" && !day.MatchString(reviewed) {
		c.fail(p, "invalid reviewed_at: %s (expected YYYY-MM-DD)", reviewed)
	}
	if old := d.get("supersedes"); old != "" && !c.allIDs[old] {
		c.fail(p, "supersedes unknown id: %s", old)
	}

	filled := func(key string) []string {
		return slices.DeleteFunc(d.list(key), func(s string) bool { return s == "" })
	}
	domains, globs, load := filled("domains"), filled("paths"), d.get("load")
	if len(domains) == 0 && len(globs) == 0 && load != "stage" {
		c.warn(p, "document has neither domains nor paths: listed in every catalog, never required")
	}
	for _, glob := range globs {
		if !matchesTree(glob, c.b.Tree) {
			c.warn(p, "paths glob matches no file: %s", glob)
		}
	}
	if inForce(status) && d.get("summary") == "" {
		c.warn(p, "no summary; it reads as (no summary) in the context catalog")
	}
	switch load {
	case "", "always", "domain", "matched":
	case "stage":
		if len(filled("stages")) == 0 {
			c.fail(p, "load: stage without stages: the document is required at no stage")
		}
	default:
		c.fail(p, "invalid load: %s (expected always, domain, matched or stage)", load)
	}
	for _, topic := range filled("topics") {
		if strings.HasPrefix(topic, "-") || strings.HasSuffix(topic, "-") || !idForm.MatchString(topic) {
			c.fail(p, "invalid topic: %s (expected [a-z0-9-], no leading or trailing '-')", topic)
		}
	}
	for _, stage := range filled("stages") {
		switch {
		case !slices.Contains(jigStages, stage):
			c.fail(p, "invalid stage: %s", stage)
		case !slices.Contains(resolvingStages, stage):
			c.warn(p, "stage %s is resolved by no skill: the document is never read at it", stage)
		}
	}
	// A document filed under domains/<d>/ claims <d>.
	if rest, ok := strings.CutPrefix(p, ".ai/knowledge/domains/"); ok {
		if folder, _, ok := strings.Cut(rest, "/"); ok && !slices.Contains(domains, folder) {
			c.fail(p, "filed under domains/%s/ but does not declare domain: %s", folder, folder)
		}
	}
	if source != "" {
		c.source(p, kind, status, source, id)
	}
}

func matchesTree(glob string, tree map[string]File) bool {
	for p := range tree {
		if globMatch(glob, p) {
			return true
		}
	}
	return false
}

func (c *check) adrName(d document, source string) {
	const form = "ADR file name must match YYYYMMDD-<slug>.md (or a legacy NNNN-<slug>.md)"
	name := path.Base(d.path)
	slug := func(stamp int) bool { return idForm.MatchString(strings.TrimSuffix(name[stamp+1:], ".md")) }
	switch {
	case datedADR.MatchString(name):
		stamp := name[:8]
		if !dayForm.MatchString(stamp) {
			c.fail(d.path, "ADR file name starts with an invalid date: %s", stamp)
			return
		}
		if !slug(8) {
			c.fail(d.path, form)
		}
		if date := d.get("date"); source == "" && stamp != strings.ReplaceAll(date, "-", "") {
			if date == "" {
				date = "none"
			}
			c.fail(d.path, "ADR file date %s does not match date: %s", stamp, date)
		}
	case oldADR.MatchString(name):
		number := name[:4]
		switch {
		case !slug(4):
			c.fail(d.path, form)
		case c.adrNumbers[number]:
			c.fail(d.path, "duplicate ADR number: %s", number)
		default:
			c.adrNumbers[number] = true
		}
	default:
		c.fail(d.path, form)
	}
}

// source judges a stub's link to an existing document.
func (c *check) source(p, kind, status, source, id string) {
	if kind != "adr" && kind != "convention" && kind != "feature" {
		if kind == "" {
			kind = "none"
		}
		c.fail(p, "source: links adr, convention or feature documents, not: %s", kind)
	}
	switch problem := sourceProblem(source); {
	case problem != "":
		c.fail(p, "invalid source '%s': %s", source, problem)
	// A stub that hands nobody its source is checked for the shape of the path only.
	case status != "proposed" && !inForce(status):
	case !c.b.Tree[source].Regular:
		c.fail(p, "source is missing, a symlink, or not tracked by git with this exact case: %s", source)
	}
	if by, ok := c.sources[source]; ok {
		c.fail(p, "source already linked by %s: %s", by, source)
		return
	}
	if id == "" {
		id = p
	}
	c.sources[source] = id
}

// links fails the relative links of the body that lead nowhere in the commit. skip is one target
// that is not followed.
func (c *check) links(d document, skip string) {
	lines := strings.Split(string(c.b.Docs[d.path]), "\n")
	if len(lines) > 0 && lines[0] == "---" {
		if end := slices.Index(lines[1:], "---"); end >= 0 {
			lines = lines[end+2:]
		}
	}
	for _, line := range lines {
		for _, link := range linkForm.FindAllString(line, -1) {
			target := link[2 : len(link)-1]
			if target == skip || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") ||
				strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "/") {
				continue
			}
			target, _, _ = strings.Cut(target, "#")
			if target != "" && !c.leadsSomewhere(path.Dir(d.path), target) {
				c.fail(d.path, "broken link: %s", target)
			}
		}
	}
}

// leadsSomewhere reports whether a target, seen from a folder of the commit, is a file or a folder
// of it. Its folder is resolved as a text first, as Jig does.
func (c *check) leadsSomewhere(folder, target string) bool {
	trimmed := strings.TrimRight(target, "/")
	at := strings.LastIndexByte(trimmed, '/')
	dir := path.Join(folder, trimmed[:at+1])
	full := path.Join(dir, trimmed[at+1:])
	above := func(p string) bool { return p == ".." || strings.HasPrefix(p, "../") }
	if above(dir) || above(full) || !c.folders[dir] {
		return false
	}
	_, file := c.b.Tree[full]
	return file || c.folders[full]
}

// requires judges the graph of "requires" as a whole. Jig reads each row back with a run of tabs
// for one, so a document without a status has its requirements read in its place.
func (c *check) requires(declared []document) {
	status := map[string]string{}
	for _, d := range declared {
		if _, ok := status[d.get("id")]; !ok {
			status[d.get("id")] = d.get("status")
		}
	}
	type node struct {
		document
		needs []string
	}
	settled := map[string]bool{}
	var open []node
	for _, d := range declared {
		needs := slices.DeleteFunc(strings.Split(strings.Join(d.list("requires"), ","), ","), func(s string) bool { return s == "" })
		if len(needs) == 0 || d.get("status") == "" {
			settled[d.get("id")] = true
			continue
		}
		open = append(open, node{d, needs})
		for _, need := range needs {
			switch s := status[need]; {
			case s == "":
				c.fail(d.path, "requires unknown id: %s", need)
				settled[need] = true
			case !inForce(s):
				c.fail(d.path, "requires inactive document: %s (status: %s)", need, s)
			}
		}
	}
	for progress := true; progress; {
		progress = false
		open = slices.DeleteFunc(open, func(n node) bool {
			if slices.ContainsFunc(n.needs, func(need string) bool { return !settled[need] }) {
				return false
			}
			settled[n.get("id")], progress = true, true
			return true
		})
	}
	for _, n := range open {
		c.fail(n.path, "requires cycle through: %s", n.get("id"))
	}
}
