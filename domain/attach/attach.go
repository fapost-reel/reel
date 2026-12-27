// Package attach works out how Reel takes Jig's place in a project and how it leaves again: from the
// files of a commit to the files of the next one. It touches no disk and starts nothing. What a person
// edited becomes a question, and nothing is given out before each has its yes.
package attach

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

var (
	// ErrRefused is a project that is not attached or detached, with the reason.
	ErrRefused = errors.New("nothing was changed")
	// ErrUnanswered is a plan with a question that has no yes.
	ErrUnanswered = errors.New("an edited file has no answer")
	// ErrMoved is a yes to a plan that is no longer the one there is. It is an ErrRefused.
	ErrMoved = fmt.Errorf("%w: the default branch or its files changed since the plan was shown: look at it again", ErrRefused)
	// ErrNoJig is a commit with no Jig to take out. It is an ErrRefused.
	ErrNoJig = fmt.Errorf("%w: there is no Jig in this project: it has no %s", ErrRefused, jigformat.ManifestPath)
)

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %w", ErrRefused, fmt.Errorf(format, args...))
}

// File is a file of a commit: git's mode and the hash of its content.
type File struct{ Mode, Blob string }

func (f File) regular() bool { return f.Mode == "100644" || f.Mode == "100755" }

// Tree is the files of one commit.
type Tree interface {
	Files() map[string]File
	Read(path string) ([]byte, error)
}

// Change is one file of the next commit. Mode "" takes the file away; Blob names a content the
// repository has already, else Content is it.
type Change struct {
	Path, Mode, Blob string
	Content          []byte
}

// Question is a place a person edited and that would go. ID names it with what was shown, so that a yes
// holds for that content alone.
type Question struct {
	ID, Path, What string
	// Was is how it was installed, nil when that is not known here; Hash is then its name in git.
	Was, Now []byte
	Hash     string
}

// Plan is what would be done.
type Plan struct {
	Questions []Question
	// Notes are for the person: what stays, or was not found.
	Notes   []string
	changes []Change

	// What Begin says of a folder that never had Jig: Bare; Blank the shared documents it adds as empty
	// forms, in their order; Profiles the checks it found; Kept the project's own files that stay.
	Bare     bool
	Blank    []string
	Profiles []Found
	Kept     []string
}

// Preview is what would change when every question had a yes. It is for showing.
func (p Plan) Preview() []Change { return p.changes }

// Changes are what a commit is made of, once every question has a yes.
func (p Plan) Changes(yes map[string]bool) ([]Change, error) {
	for _, q := range p.Questions {
		if !yes[q.ID] {
			return nil, fmt.Errorf("%w: %s", ErrUnanswered, q.Path)
		}
	}
	return p.changes, nil
}

func (p *Plan) ask(file, what, hash string, was, now []byte) {
	id := file + " " + jigformat.BlobHash("", now)
	p.Questions = append(p.Questions, Question{ID: id, Path: file, What: what, Was: was, Now: now, Hash: hash})
}

func (p *Plan) remove(file string) { p.changes = append(p.changes, Change{Path: file}) }

// write gives a file a content, and keeps the mode it has.
func (p *Plan) write(files map[string]File, file string, content []byte) {
	mode := "100644"
	if f, there := files[file]; there {
		mode = f.Mode
	}
	p.changes = append(p.changes, Change{Path: file, Mode: mode, Content: content})
}

// RecordPath says that Reel is attached. What was taken away and put it does not say: detaching reads
// that in the project's history, so that no edit of this file can take a file away.
const RecordPath = ".reel/attached.json"

type record struct {
	Schema int    `json:"schema"`
	Jig    string `json:"jig"`
}

// The part of AGENTS.md that is Reel's, and the lines around Reel's part of Codex's configuration.
const (
	ReelBegin  = "<!-- reel:begin -->"
	ReelEnd    = "<!-- reel:end -->"
	codexBegin = "# reel:begin"
	codexEnd   = "# reel:end"
	codexBlock = codexBegin + "\n[mcp_servers.reel]\ncommand = \"reel\"\nargs = [\"mcp\"]\n" + codexEnd + "\n"
)

const (
	instructions   = "AGENTS.md"
	claudeSettings = ".claude/settings.json"
	codexHooks     = ".codex/hooks.json"
	claudeServers  = ".mcp.json"
	codexConfig    = ".codex/config.toml"
	claudeSkill    = ".claude/skills/reel/SKILL.md"
	codexSkill     = ".agents/skills/reel/SKILL.md"
)

var (
	//go:embed kit/skill.md
	skill []byte
	//go:embed kit/section.md
	section []byte
)

// profiles are named by the manifest and stay: they say what the project's checks are, and Reel's own
// checks read them.
const profiles = ".ai/profiles/"

// machinery are the folders Jig installs files in.
var machinery = []string{".ai/scripts/", ".ai/templates/", profiles, ".claude/skills/", ".claude/agents/", ".codex/skills/", ".codex/agents/"}

// listed are the files of the manifest, each once and each in a folder of Jig's.
func listed(m jigformat.Manifest) (map[string]string, []string, error) {
	hashes, order := map[string]string{}, []string(nil)
	for _, f := range m.Files {
		inside := slices.ContainsFunc(machinery, func(dir string) bool { return strings.HasPrefix(f.Path, dir) })
		if _, twice := hashes[f.Path]; twice || !inside || path.Clean(f.Path) != f.Path {
			return nil, nil, refuse("%s names %q, which is no file of Jig's or is there twice", jigformat.ManifestPath, f.Path)
		}
		hashes[f.Path], order = f.Hash, append(order, f.Path)
	}
	return hashes, order, nil
}

// free refuses a path that something else stands in the way of: a file where a folder is needed, or a
// folder in the file's own place, which git would replace with all that is in it.
func free(files map[string]File, file string) error {
	for other := range files {
		if strings.HasPrefix(other, file+"/") {
			return refuse("%s is a folder, where a file is needed", file)
		}
	}
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		if _, there := files[dir]; there {
			return refuse("%s is a file or a link, where a folder is needed", dir)
		}
	}
	return nil
}

// shared reads a file that the project and a tool write together; nil where there is none.
func shared(tree Tree, files map[string]File, file string) ([]byte, error) {
	f, there := files[file]
	if !there {
		return nil, free(files, file)
	}
	if !f.regular() {
		return nil, refuse("%s is a link; Reel writes through none", file)
	}
	return tree.Read(file)
}

// Attach plans taking Jig's machinery out of a commit and putting Reel's skill and tools in its place.
func Attach(tree Tree) (Plan, error) {
	p := &Plan{}
	if err := p.attach(tree); err != nil {
		return Plan{}, err
	}
	return *p, nil
}

func (p *Plan) attach(tree Tree) error {
	files := tree.Files()
	at, hasJig := files[jigformat.ManifestPath]
	_, attached := files[RecordPath]
	switch {
	case attached && hasJig:
		return refuse("the project has Reel's record %s and Jig's manifest both: Jig was put back. Take %s away in a commit, then attach again", RecordPath, RecordPath)
	case attached:
		return refuse("Reel is attached to this project already")
	case !hasJig || !at.regular():
		return ErrNoJig
	}
	text, err := tree.Read(jigformat.ManifestPath)
	if err != nil {
		return err
	}
	m, err := jigformat.ParseManifest(text)
	if err != nil {
		return refuse("%w", err)
	}
	if m.Mode == "link" {
		return refuse("Jig is linked into this project and not copied, so its manifest names no file. Run `jig init` without --link first")
	}
	if config, there := files[".ai/config.yaml"]; there && config.regular() {
		text, err := tree.Read(".ai/config.yaml")
		if err != nil {
			return err
		}
		if _, err := jigformat.ParseConfig(text); err != nil {
			return refuse(".ai/config.yaml: %w", err)
		}
	}
	hashes, order, err := listed(m)
	if err != nil {
		return err
	}
	for _, file := range order {
		f, there := files[file]
		if !there || strings.HasPrefix(file, profiles) {
			continue
		}
		if !f.regular() || f.Blob != hashes[file] {
			now, err := tree.Read(file)
			if err != nil {
				return err
			}
			what := "it was changed since Jig installed it"
			if !f.regular() {
				what = "it is a link now, to"
			}
			p.ask(file, what, hashes[file], nil, now)
		}
		p.remove(file)
	}
	p.remove(jigformat.ManifestPath)
	if err := p.takeHooks(tree, files, m); err != nil {
		return err
	}
	if err := p.takeSection(tree, files, m); err != nil {
		return err
	}
	return p.connect(tree, files, m)
}

func (p *Plan) takeHooks(tree Tree, files map[string]File, m jigformat.Manifest) error {
	for _, file := range []string{claudeSettings, codexHooks} {
		text, err := shared(tree, files, file)
		if err != nil {
			return err
		}
		out, cut, err := cutHooks(text)
		if err != nil {
			return refuse("%s: %w; take Jig's hooks out of it yourself", file, err)
		}
		if len(cut) == 0 {
			continue
		}
		var recorded, others []string
		for _, h := range cut {
			if slices.Contains(m.Hooks, jigformat.ManifestFile{Hash: groupHash(h.group), Path: file}) {
				recorded = append(recorded, h.event)
			} else {
				others = append(others, h.event+": "+string(h.group))
			}
		}
		if len(others) > 0 {
			p.ask(file, "a hook that calls Jig is not the one Jig installed; the whole group goes", "", nil, []byte(strings.Join(others, "\n")+"\n"))
		}
		// Jig made the file itself when nothing but its own group stood there.
		if len(recorded) == 1 && len(others) == 0 && compact(bytes.TrimPrefix(text, bom)) == fmt.Sprintf(`{"hooks":{%q:[%s]}}`, recorded[0], compact(cut[0].group)) {
			p.remove(file)
			continue
		}
		p.write(files, file, out)
	}
	return nil
}

// likeOf is a text with the line endings of a file.
func likeOf(file, text []byte) []byte {
	if first, _, _ := bytes.Cut(file, []byte("\n")); bytes.HasSuffix(first, []byte("\r")) {
		return bytes.ReplaceAll(text, []byte("\n"), []byte("\r\n"))
	}
	return text
}

// after is a text put after a file, with an empty line between them.
func after(file, text []byte) []byte {
	if len(file) > 0 && !bytes.HasSuffix(file, []byte("\n")) {
		file = slices.Concat(file, likeOf(file, []byte("\n")))
	}
	if len(file) > 0 {
		file = slices.Concat(file, likeOf(file, []byte("\n")))
	}
	return slices.Concat(file, likeOf(file, text))
}

func (p *Plan) takeSection(tree Tree, files map[string]File, m jigformat.Manifest) error {
	text, err := shared(tree, files, instructions)
	if err != nil {
		return err
	}
	jigs, err := jigformat.FindSection(text, jigformat.JigBegin, jigformat.JigEnd)
	if err != nil {
		return refuse("%s: %w; mend them first", instructions, err)
	}
	ours, err := jigformat.FindSection(text, ReelBegin, ReelEnd)
	if err != nil {
		return refuse("%s: %w; mend them first", instructions, err)
	}
	if jigs.Found && jigformat.BlobHash(m.Section.Hash, jigs.Inside()) != m.Section.Hash {
		p.ask(instructions, "Jig's section was changed since Jig wrote it", "", p.template(tree, files, m), jigs.Inside())
	}
	switch {
	case jigs.Found && ours.Found:
		text = slices.Concat(jigs.Head, jigs.Tail)
	case jigs.Found:
		text = slices.Concat(jigs.Head, likeOf(text, section), jigs.Tail)
	case !ours.Found:
		if text == nil {
			text = []byte("# Agent instructions\n")
		}
		text = after(text, section)
	default:
		return nil
	}
	p.write(files, instructions, text)
	return nil
}

// template is Jig's section as it was written, from the template beside it, or nil.
func (p *Plan) template(tree Tree, files map[string]File, m jigformat.Manifest) []byte {
	const at = ".ai/templates/AGENTS.md"
	if f := files[at]; !f.regular() {
		return nil
	}
	text, err := tree.Read(at)
	if err != nil {
		return nil
	}
	s, err := jigformat.FindSection(text, jigformat.JigBegin, jigformat.JigEnd)
	if err != nil || !s.Found || jigformat.BlobHash(m.Section.Hash, s.Inside()) != m.Section.Hash {
		return nil
	}
	return s.Inside()
}

// connect puts Reel's skill and the way to its tools for the runtimes Jig was installed for.
func (p *Plan) connect(tree Tree, files map[string]File, m jigformat.Manifest) error {
	put := func(file string, start []byte, edit func([]byte) ([]byte, error)) error {
		text, err := shared(tree, files, file)
		if err != nil {
			return err
		}
		if text == nil {
			text = start
		}
		out, err := edit(text)
		if err != nil {
			return refuse("%s: %w", file, err)
		}
		if _, there := files[file]; !there || !bytes.Equal(out, text) {
			p.write(files, file, out)
		}
		return nil
	}
	whole := func(now []byte) ([]byte, error) {
		if len(now) > 0 && !bytes.Equal(now, skill) {
			return nil, errors.New("another skill has this name already; move it away first")
		}
		return skill, nil
	}
	if slices.Contains(m.Adapters, "claude") {
		if err := errors.Join(put(claudeSkill, nil, whole), put(claudeServers, []byte("{\n}\n"), putServer)); err != nil {
			return err
		}
	}
	if slices.Contains(m.Adapters, "codex") {
		if err := errors.Join(put(codexSkill, nil, whole), put(codexConfig, nil, putCodex)); err != nil {
			return err
		}
	}
	if err := free(files, RecordPath); err != nil {
		return err
	}
	text, err := json.MarshalIndent(record{1, m.Version}, "", "  ")
	if err != nil {
		return err
	}
	p.write(files, RecordPath, append(text, '\n'))
	return nil
}

// otherServer is the header of a table of another server.
var otherServer = regexp.MustCompile(`^\s*\[\s*mcp_servers\s*\.\s*(?:"([^"\\]*)"|'([^']*)'|([A-Za-z0-9_-]+))\s*[\].]`)

// putCodex adds Reel's tools to Codex's configuration. Reel reads no TOML: a file that names MCP
// servers in another way than by the header of another one's table is refused, since a table that is
// there twice breaks the whole file.
func putCodex(file []byte) ([]byte, error) {
	s, err := jigformat.FindSection(file, codexBegin, codexEnd)
	if err != nil {
		return nil, err
	}
	if s.Found && bytes.Equal(bytes.ReplaceAll(s.Whole, []byte("\r"), nil), []byte(codexBlock)) {
		return file, nil
	}
	if err := noOther(file); err != nil {
		return nil, err
	}
	return after(file, []byte(codexBlock)), nil
}

// noOther refuses a configuration of Codex that may have a server named reel.
func noOther(file []byte) error {
	for line := range strings.Lines(string(file)) {
		if !strings.Contains(line, "mcp_servers") || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if name := otherServer.FindStringSubmatch(line); name == nil || name[1]+name[2]+name[3] == "reel" {
			return fmt.Errorf("it may have a server named reel of its own (%s); take it out first", strings.TrimSpace(line))
		}
	}
	return nil
}
