package verify

// A change that no check reads passes with one line (Jig's verify/inert.ts). Jig takes every document
// and more for unread unless a map says otherwise. Reel passes less: the full set, which would run here,
// may read what no name of a file tells, and a "-" in a map may only leave a check to CI. So only a
// change of documents can be unread, and only when nothing in the tree keeps, embeds or names one; then
// two plans have to agree that the checks skip it and would start for another change.

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	documentExtensions = []string{".md", ".mdx", ".rst", ".txt"}
	// dataFolders hold what tests and pages read.
	dataFolders = []string{"tests", "test", "__tests__", "spec", "fixtures", "__fixtures__", "testdata", "golden", "__snapshots__",
		"snapshots", "__mocks__", "stubs", "schemas", "templates", "views", "resources", "content", "skills", "profiles"}
	// plainTest is one command of a tool that reads no document unless a test does.
	plainTest = regexp.MustCompile("^(vitest|jest)([ \t][^&|;<>`$\n\r]*)?$")
	// toolFolders hold what Jig, the agents and CI are told. All of them name documents.
	toolFolders = []string{".ai/", ".claude/", ".codex/", ".agents/", ".cursor/", ".github/workflows/"}
	otherLocks  = []string{"composer.lock", "go.sum", "Gemfile.lock", "Cargo.lock", "Package.resolved"}
)

// embedPattern finds the directive by which go puts files into the program.
const embedPattern = "^[[:space:]]*//go:embed[[:space:]]"

// IsDocument says whether a file is a document by its name.
func IsDocument(name string) bool {
	return slices.Contains(documentExtensions, strings.ToLower(path.Ext(name)))
}

// unread is the result of a change that no check reads, nil when the checks have to run. whole is the
// plan of the full set, when one was made.
func (c *checks) unread(ctx context.Context, names []string) (out *result, whole []*result, err error) {
	if c.req.Search == nil || c.stack == nil || len(c.req.Changed) == 0 || slices.ContainsFunc(c.req.Changed, c.judges) ||
		slices.ContainsFunc(c.req.Changed, func(name string) bool { return !IsDocument(name) || c.files[name] }) {
		return nil, nil, nil
	}
	// Before any command: the first one empties the folder the search works in.
	why, err := c.reader(ctx)
	if why != "" {
		c.tell("the checks run: " + why)
	}
	if err != nil || why != "" {
		return nil, nil, err
	}
	var narrowed []*result
	for _, name := range names {
		planned, err := c.plan(ctx, []string{name}, true, false)
		if err != nil {
			return nil, nil, err
		}
		started := func(r *result) bool {
			return r.unknown || slices.ContainsFunc(r.lines, func(l line) bool { return l.state != "skip" })
		}
		if slices.ContainsFunc(planned, started) {
			return nil, nil, nil
		}
		narrowed = append(narrowed, planned...)
	}
	if whole, err = c.plan(ctx, names, false, false); err != nil || !inert(narrowed, whole) {
		return nil, whole, err
	}
	note := "no check reads what changed: " + listed(c.req.Changed)
	return &result{profile: "verify", unread: true, lines: []line{{state: "pass", text: "verify: " + note, note: note}}}, nil, nil
}

// inert says whether the two plans prove the change unread: the narrowed one starts nothing, leaves
// nothing to CI and lacks no tool, both name the same checks, and the whole one would start one.
func inert(narrowed, whole []*result) bool {
	type check struct{ profile, name string }
	skipped, named, starts := map[check]bool{}, map[check]bool{}, false
	for _, r := range narrowed {
		if r.unknown || r.needsTool {
			return false
		}
		for _, l := range r.lines {
			if l.state != "skip" || strings.Contains(l.text, "full set left to") {
				return false
			}
			skipped[check{r.profile, l.check}] = true
		}
	}
	for _, r := range whole {
		if r.unknown {
			return false
		}
		for _, l := range r.lines {
			k := check{r.profile, l.check}
			if !skipped[k] {
				return false
			}
			named[k] = true
			switch l.state {
			case "skip":
			case "full", "filtered", "conditional":
				starts = true
			default:
				return false
			}
		}
	}
	return starts && len(named) == len(skipped)
}

// reader says why a check, a test or the build may read a changed document, "" when nothing does.
func (c *checks) reader(ctx context.Context) (string, error) {
	if why, err := c.readingScript(); why != "" || err != nil {
		return why, err
	}
	docs := c.req.Changed
	for _, doc := range docs {
		folders := strings.Split(strings.ToLower(path.Dir(doc)), "/")
		switch {
		case slices.ContainsFunc(folders, func(f string) bool { return slices.Contains(dataFolders, f) }):
			return "`" + quoted(doc) + "` lies in a folder of data", nil
		// Such a name cannot be searched for.
		case strings.ContainsFunc(doc, unicode.IsControl):
			return "`" + quoted(doc) + "` cannot be searched for", nil
		}
	}
	// Nobody sees where a link leads.
	for name, link := range c.files {
		if link && notATools(name) {
			return "a link such as `" + quoted(name) + "` may lead to a changed document", nil
		}
	}
	embedding, err := c.req.Search(ctx, embedPattern)
	if err != nil {
		return "", err
	}
	for _, name := range embedding {
		dir := path.Dir(name)
		if strings.HasSuffix(name, ".go") && slices.ContainsFunc(docs, func(d string) bool { return dir == "." || strings.HasPrefix(d, dir+"/") }) {
			return "`" + quoted(name) + "` embeds files beside a changed document", nil
		}
	}
	found, err := c.req.Search(ctx, naming(docs))
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(found, func(name string) bool { return !IsDocument(name) && notATools(name) }); i >= 0 {
		return "`" + quoted(found[i]) + "` names a changed document", nil
	}
	return "", nil
}

// readingScript says which script of package.json may read documents, though a narrowed run would not
// start it: prettier and markdownlint do, and so does eslint by a plugin that no file here names.
func (c *checks) readingScript() (string, error) {
	const name = "package.json"
	link, there := c.files[name]
	if !there || !slices.Contains(c.stack.order, "node") {
		return "", nil
	}
	var (
		text     string
		err      error
		manifest struct{ Scripts map[string]string }
	)
	// A link is not read in a snapshot.
	if !link {
		text, err = c.read(name)
	}
	if link || err != nil || json.Unmarshal([]byte(text), &manifest) != nil {
		return "the scripts of `package.json` cannot be read", err
	}
	for _, script := range []string{"test", "lint"} {
		// The manager runs the two around it as well.
		for _, run := range []string{"pre" + script, script, "post" + script} {
			command, there := manifest.Scripts[run]
			if there && (script == "lint" || !plainTest.MatchString(command)) {
				return "the script " + run + " of `package.json` may read documents", nil
			}
		}
	}
	return "", nil
}

// naming is a POSIX extended regular expression of a line that may name one of the documents: by its
// name, or by the word of a folder above it or of its extension, however it is written. Markdown is one
// kind: /\.mdx?$/ and markdownlint read both of its extensions.
func naming(docs []string) string {
	// The b of \bdocs is of the escape and not of the word.
	const before = `(^|[^[:alnum:]_-]|\\[a-z])`
	word := func(w string) string { return before + regexp.QuoteMeta(w) + "([^[:alnum:]_-]|$)" }
	var out []string
	for _, doc := range docs {
		out = append(out, regexp.QuoteMeta(path.Base(doc)))
		if ext := strings.ToLower(path.Ext(doc)); ext == ".md" || ext == ".mdx" {
			out = append(out, before+"md([^[:alnum:]_-]|x|$)", "markdown")
		} else {
			out = append(out, word(strings.TrimPrefix(ext, ".")))
		}
		for dir := path.Dir(doc); dir != "."; dir = path.Dir(dir) {
			// Every project with Jig names .ai.
			if folder := path.Base(dir); folder != ".ai" {
				out = append(out, word(folder))
			}
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), "|")
}

// notATools says whether a file may be of a check: not of what Jig, the agents, git and an editor keep
// for themselves, not installed, and no lock.
func notATools(name string) bool {
	parts := strings.Split(name, "/")
	folders, base := parts[:len(parts)-1], parts[len(parts)-1]
	return !strings.HasPrefix(base, ".") && !slices.ContainsFunc(toolFolders, func(f string) bool { return strings.HasPrefix(name, f) }) &&
		!slices.Contains(folders, "vendor") && !slices.Contains(folders, "node_modules") &&
		!slices.Contains(nodeLocks, base) && !slices.Contains(otherLocks, base) && !slices.Contains(pythonLocks, base)
}
