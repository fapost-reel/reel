package attach

import (
	"bytes"
	"embed"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/jigformat"
)

// The three shared documents, which a connection adds as empty forms or with what a person accepted.
const (
	Glossary     = ".ai/knowledge/GLOSSARY.md"
	Architecture = ".ai/knowledge/ARCHITECTURE.md"
	Rules        = ".ai/knowledge/RULES.md"
)

const (
	// kitJig is the Jig the files under kit/ are copied from, byte for byte: its forms of the knowledge
	// and its check profiles.
	kitJig = "1.5.0"

	claudeInstructions = "CLAUDE.md"
	claudeInclude      = "@AGENTS.md\n"
	processFile        = ".reel/process.yaml"
	configFile         = ".ai/config.yaml"
	gitignore          = ".gitignore"
)

var (
	//go:embed kit/knowledge kit/profiles
	forms embed.FS
	//go:embed kit/config.yaml
	beginConfig string
	//go:embed kit/process.yaml
	beginProcess []byte
)

// ignored stay on each Mac: tasks, the queue and a person's own settings.
var ignored = []string{".ai/workspace", ".ai/runtime", ".ai/config.local.yaml"}

// jigSkill is a skill Jig installed for one of its runtimes.
var jigSkill = regexp.MustCompile(`^\.(claude|agents|codex)/skills/jig-`)

// Found is a check profile and the file that asks for it, "" for the one every project has.
type Found struct{ Name, Because string }

// Begin plans putting Reel and an empty .ai/ into a commit that never had Jig. main is its default
// branch. A file the project has is never written over.
func Begin(tree Tree, main string) (Plan, error) {
	p := &Plan{Bare: true}
	if err := p.begin(tree, main); err != nil {
		return Plan{}, err
	}
	return *p, nil
}

func (p *Plan) begin(tree Tree, main string) error {
	files := tree.Files()
	if _, there := files[RecordPath]; there {
		return refuse("Reel is attached to this project already")
	}
	if err := traces(tree, files); err != nil {
		return err
	}
	// add puts a file where the project has none, and names its own where it has one.
	add := func(file string, content []byte) error {
		if _, there := files[file]; there {
			p.Kept = append(p.Kept, file)
			return nil
		}
		if err := free(files, file); err != nil {
			return err
		}
		p.write(files, file, content)
		return nil
	}
	for _, file := range []string{Glossary, Architecture, Rules} {
		content, err := forms.ReadFile("kit/knowledge/" + strings.TrimPrefix(file, ".ai/knowledge/"))
		if err != nil {
			return err
		}
		if _, there := files[file]; !there {
			p.Blank = append(p.Blank, file)
		}
		if err := add(file, content); err != nil {
			return err
		}
	}
	listed, err := p.detect(files)
	if err != nil {
		return err
	}
	config := strings.NewReplacer("{profiles}", strings.Join(listed, ", "), "{main}", main).Replace(beginConfig)
	if err := add(configFile, []byte(config)); err != nil {
		return err
	}
	for _, found := range p.Profiles {
		content, err := forms.ReadFile("kit/profiles/" + found.Name + "/profile.yaml")
		if err != nil {
			return err
		}
		if err := add(".ai/profiles/"+found.Name+"/profile.yaml", content); err != nil {
			return err
		}
	}
	if err := add(processFile, beginProcess); err != nil {
		return err
	}
	if err := p.ignore(tree, files); err != nil {
		return err
	}
	none := jigformat.Manifest{Adapters: []string{"claude", "codex"}, Version: kitJig}
	if err := p.takeSection(tree, files, none); err != nil {
		return err
	}
	if _, there := files[claudeInstructions]; !there {
		if err := free(files, claudeInstructions); err != nil {
			return err
		}
		p.write(files, claudeInstructions, []byte(claudeInclude))
	}
	return p.connect(tree, files, none)
}

// traces refuses a project that has something of Jig and no manifest: Jig and Reel never end in one
// commit, and Reel cannot tell what of it to take out.
func traces(tree Tree, files map[string]File) error {
	found := func(what string) error {
		return refuse("the project has no %s, but %s: it may be a part of Jig. Run `jig init` there, or take that away in a commit", jigformat.ManifestPath, what)
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		switch {
		case file == jigformat.ManifestPath || strings.HasPrefix(file, jigformat.ManifestPath+"/"):
			return found("something else stands in its place")
		case file == ".ai/scripts/jig" || jigSkill.MatchString(file):
			return found("it has " + file)
		}
	}
	text, err := shared(tree, files, instructions)
	if err != nil {
		return err
	}
	if s, err := jigformat.FindSection(text, jigformat.JigBegin, jigformat.JigEnd); err != nil || s.Found {
		return found(instructions + " has Jig's section")
	}
	for _, file := range []string{claudeSettings, codexHooks} {
		text, err := shared(tree, files, file)
		if err != nil {
			return err
		}
		switch _, cut, err := cutHooks(text); {
		case err != nil:
			return refuse("%s cannot be read: %w", file, err)
		case len(cut) > 0:
			return found(file + " has hooks that call Jig")
		}
	}
	return nil
}

// ignore adds the lines git is to pass over that .gitignore lacks, at its end.
func (p *Plan) ignore(tree Tree, files map[string]File) error {
	text, err := shared(tree, files, gitignore)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for line := range strings.Lines(string(text)) {
		has[strings.TrimRight(line, "\r\n")] = true
	}
	var missing []byte
	for _, line := range ignored {
		if !has[line] {
			missing = append(missing, line+"\n"...)
		}
	}
	if missing == nil {
		return nil
	}
	out := slices.Clone(text)
	if len(out) > 0 && !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, likeOf(text, []byte("\n"))...)
	}
	p.write(files, gitignore, append(out, likeOf(text, missing)...))
	return nil
}

// noSource are folders no stack's own files are looked for in, as `jig init` has it.
var noSource = []string{"node_modules", "vendor", ".venv", "venv", ".dart_tool", ".ai"}

// detect fills Profiles as `jig init` finds them in the files, and gives those the config names: each
// but the bases that another one of them extends.
func (p *Plan) detect(files map[string]File) (listed []string, err error) {
	var paths []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		parts := strings.Split(file, "/")
		if !slices.ContainsFunc(parts[:len(parts)-1], func(dir string) bool { return slices.Contains(noSource, dir) }) {
			paths = append(paths, file)
		}
	}
	all, err := fs.ReadDir(forms, "kit/profiles")
	if err != nil {
		return nil, err
	}
	profile := func(name string) ([]byte, error) { return forms.ReadFile("kit/profiles/" + name + "/profile.yaml") }
	because := map[string]string{}
	bases := map[string]bool{}
	for _, entry := range all {
		content, err := profile(entry.Name())
		if err != nil {
			return nil, err
		}
		file, matches := matching(profileValue(content, "detect"), paths)
		if entry.Name() == "generic" || !matches {
			continue
		}
		because[entry.Name()] = file
		// The bases a profile extends come with it, detected or not, and are not named in the config.
		for base := profileValue(content, "extends"); base != "" && !bases[base]; base = profileValue(content, "extends") {
			bases[base] = true
			if content, err = profile(base); err != nil {
				return nil, err
			}
		}
	}
	p.Profiles, listed = []Found{{Name: "generic"}}, []string{"generic"}
	for _, entry := range all {
		name := entry.Name()
		file, matched := because[name]
		if matched || bases[name] {
			p.Profiles = append(p.Profiles, Found{name, file})
		}
		if matched && !bases[name] {
			listed = append(listed, name)
		}
	}
	return listed, nil
}

// profileValue is what a profile's line says for a key.
func profileValue(profile []byte, key string) string {
	for line := range strings.Lines(string(profile)) {
		if rest, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// matching is the first path that one of the globs of a `detect: [..]` line matches. As in Jig, `*`
// goes over folders too and `**/` is a `*`, so only a glob with no star at its start is held to the top.
func matching(detect string, paths []string) (string, bool) {
	list, ok := strings.CutPrefix(detect, "[")
	if list, ok = strings.CutSuffix(list, "]"); !ok {
		return "", false
	}
	for glob := range strings.SplitSeq(list, ",") {
		glob = strings.Trim(strings.TrimSpace(glob), `"`)
		glob = strings.ReplaceAll(strings.ReplaceAll(glob, "**/", "*"), "**", "*")
		if glob == "" {
			continue
		}
		re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(glob), `\*`, ".*") + "$")
		if i := slices.IndexFunc(paths, re.MatchString); i >= 0 {
			return paths[i], true
		}
	}
	return "", false
}

// Content is what the plan writes into a file, false where it writes none.
func (p Plan) Content(file string) ([]byte, bool) {
	at := slices.IndexFunc(p.changes, func(c Change) bool { return c.Path == file && c.Mode != "" })
	if at < 0 {
		return nil, false
	}
	return p.changes[at].Content, true
}

// AddBoard is the plan with process, the process file with a section board at its end, in place of what it
// did with that file. Where the plan itself begins the config, pattern says that it names the issues so
// numbered there too; a config of the project's is not touched. Whoever read the file for process has refused a link
// or a folder in its place.
func (p Plan) AddBoard(tree Tree, process []byte, numbers external.Numbers) (with Plan, pattern bool, err error) {
	with = p
	with.changes = slices.DeleteFunc(slices.Clone(p.changes), func(c Change) bool { return c.Path == processFile })
	with.Kept = slices.DeleteFunc(slices.Clone(p.Kept), func(file string) bool { return file == processFile })
	with.write(tree.Files(), processFile, process)
	at := slices.IndexFunc(with.changes, func(c Change) bool { return c.Path == configFile })
	if at < 0 {
		return with, false, nil
	}
	config := append(slices.Clone(with.changes[at].Content), "task.issue_pattern: '"+numbers.Pattern+"'\n"...)
	issue := numbers.Example
	if known, err := jigformat.IssuePatternOf(config); err != nil || known.In(issue) != issue {
		return p, false, refuse("Reel cannot tell an issue such as %q at the start of a task's id, so no card would move: choose another project", issue)
	}
	with.changes[at].Content = config
	return with, true, nil
}

// Fill is the plan with the texts a person accepted in place of empty forms, by their paths. A text for
// a file the plan does not add as an empty form is of another plan.
func (p Plan) Fill(knowledge map[string]string) (Plan, error) {
	for file, text := range knowledge {
		if !slices.Contains(p.Blank, file) {
			return Plan{}, ErrMoved
		}
		if err := Sound(file, text); err != nil {
			return Plan{}, refuse("%w", err)
		}
	}
	p.changes = slices.Clone(p.changes)
	for i, c := range p.changes {
		if text, accepted := knowledge[c.Path]; accepted {
			p.changes[i].Content = []byte(text)
		}
	}
	return p, nil
}
