package attach

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Detach plans bringing Jig back into a commit. attached is the commit that attached Reel and before the
// one it was made on. attached may hold the team's work too, when the branch was squashed with it: what
// Reel put is what Attach gives on before, and all else in attached is the team's.
func Detach(now, before, attached Tree) (Plan, error) {
	d := detaching{now: side{now, now.Files()}, before: side{before, before.Files()}, attached: side{attached, attached.Files()}}
	_, hadJig := d.before.files[jigformat.ManifestPath]
	// A project that another version attached may give no plan now: then every part is looked at by itself.
	made := Attach
	if !hadJig {
		// The branch of the config is not looked at here: only shared files are given back.
		made = func(tree Tree) (Plan, error) { return Begin(tree, "main") }
	}
	if p, err := made(before); err == nil {
		d.put = map[string]File{}
		for _, c := range p.changes {
			if c.Mode != "" {
				// The record's name says which hash the repository uses.
				d.put[c.Path] = File{c.Mode, jigformat.BlobHash(d.attached.files[RecordPath].Blob, c.Content)}
			}
		}
	}
	plan := d.plan
	if !hadJig {
		plan = d.leave
	}
	if err := plan(); err != nil {
		return Plan{}, err
	}
	return d.Plan, nil
}

type side struct {
	Tree
	files map[string]File
}

// shared reads a shared file of one of the commits; nil where there is none.
func (s side) shared(file string) ([]byte, error) { return shared(s.Tree, s.files, file) }

type detaching struct {
	Plan
	now, before, attached side
	// put are the files as Reel alone wrote them when it attached, nil when that is not known.
	put map[string]File
}

// Attached reports whether a commit's record is one this Reel can detach by, or why not.
func Attached(tree Tree) error {
	files := tree.Files()
	f, there := files[RecordPath]
	if !there || !f.regular() {
		return refuse("Reel is not attached to this project: it has no %s", RecordPath)
	}
	text, err := tree.Read(RecordPath)
	if err != nil {
		return err
	}
	var r record
	if err := json.Unmarshal(text, &r); err != nil || r.Schema != 1 {
		return refuse("%s is not in a form this Reel knows; a newer Reel may have written it", RecordPath)
	}
	if _, there := files[jigformat.ManifestPath]; there {
		return refuse("Jig is back in this project already: it has %s. To have Reel here again, take %s away in a commit and attach again", jigformat.ManifestPath, RecordPath)
	}
	return nil
}

func (d *detaching) plan() error {
	if err := Attached(d.now); err != nil {
		return err
	}
	text, err := d.before.Read(jigformat.ManifestPath)
	if err != nil {
		return refuse("the commit before Reel was attached has no Jig: %w", err)
	}
	m, err := jigformat.ParseManifest(text)
	if err != nil {
		return refuse("%w", err)
	}
	_, order, err := listed(m)
	if err != nil {
		return err
	}
	var taken []string
	for _, file := range append(order, jigformat.ManifestPath) {
		was, had := d.before.files[file]
		if _, stayed := d.attached.files[file]; !had || stayed || strings.HasPrefix(file, profiles) {
			continue
		}
		if err := free(d.now.files, file); err != nil {
			return err
		}
		if f, there := d.now.files[file]; there && f != was {
			taken = append(taken, file)
			continue
		}
		d.changes = append(d.changes, Change{Path: file, Mode: was.Mode, Blob: was.Blob})
	}
	if len(taken) > 0 {
		return refuse("other files stand where Jig's belong: %s", strings.Join(taken, ", "))
	}
	for _, one := range []struct {
		file string
		undo func(string, []byte) ([]byte, error)
	}{{instructions, d.section}, {claudeSettings, d.hooks}, {codexHooks, d.hooks}, {claudeServers, d.server}, {codexConfig, d.codex}} {
		if err := d.restore(one.file, one.undo); err != nil {
			return err
		}
	}
	return d.skills()
}

// skills takes Reel's skills and its record away.
func (d *detaching) skills() error {
	for _, file := range []string{claudeSkill, codexSkill} {
		_, there := d.attached.files[file]
		_, still := d.now.files[file]
		if _, had := d.before.files[file]; had || !there || !still {
			continue
		}
		now, err := d.now.Read(file)
		if err != nil {
			return err
		}
		if !d.now.files[file].regular() || !bytes.Equal(now, skill) {
			d.ask(file, "it is not as this Reel puts it", "", skill, now)
		}
		d.remove(file)
	}
	d.remove(RecordPath)
	return nil
}

// leave takes Reel's parts out of a project that never had Jig. Its knowledge, settings and checks, the
// lines of .gitignore and whatever else stands under .reel/ are the team's and stay.
func (d *detaching) leave() error {
	d.Bare = true
	if err := Attached(d.now); err != nil {
		return err
	}
	for _, one := range []struct {
		file string
		undo func(string, []byte) ([]byte, error)
	}{{instructions, d.dropSection}, {claudeServers, d.dropServer}, {codexConfig, d.dropCodex}} {
		if err := d.restore(one.file, one.undo); err != nil {
			return err
		}
	}
	for _, one := range []struct {
		file string
		put  []byte
	}{{processFile, beginProcess}, {claudeInstructions, []byte(claudeInclude)}} {
		if err := d.drop(one.file, one.put); err != nil {
			return err
		}
	}
	d.Notes = append(d.Notes, "Knowledge, specifications, tasks and the checks under .ai/ stay. To run this project in Jig, run `jig init` in it.")
	return d.skills()
}

// drop takes away a file of Reel's that the connecting commit added, and asks when it is not as Reel put it.
func (d *detaching) drop(file string, put []byte) error {
	_, had := d.before.files[file]
	_, added := d.attached.files[file]
	f, still := d.now.files[file]
	if had || !added || !still {
		return nil
	}
	now, err := d.now.Read(file)
	if err != nil {
		return err
	}
	if !f.regular() || !bytes.Equal(bytes.ReplaceAll(now, []byte("\r"), nil), put) {
		d.ask(file, "it is not as this Reel puts it", "", put, now)
	}
	d.remove(file)
	return nil
}

// cut is a shared file without Reel's part, and without the empty line that was put before it.
func cut(s jigformat.Marked) []byte {
	head := s.Head
	if len(s.Tail) == 0 {
		for bytes.HasSuffix(head, []byte("\n\n")) {
			head = head[:len(head)-1]
		}
	}
	return slices.Concat(head, s.Tail)
}

func (d *detaching) dropSection(file string, text []byte) ([]byte, error) {
	s, err := d.ours(file, ReelBegin, ReelEnd, text, section)
	if err != nil || !s.Found {
		return text, err
	}
	return cut(s), nil
}

func (d *detaching) dropServer(file string, text []byte) ([]byte, error) {
	return d.server(file, text)
}

func (d *detaching) dropCodex(file string, text []byte) ([]byte, error) {
	out, err := d.codex(file, text)
	if err != nil || bytes.Equal(out, text) {
		return out, err
	}
	s, err := jigformat.FindSection(text, codexBegin, codexEnd)
	return cut(s), err
}

// restore gives a shared file back as it was when nobody but Reel touched it. Otherwise it takes only
// Reel's part out and puts Jig's in.
func (d *detaching) restore(file string, undo func(string, []byte) ([]byte, error)) error {
	was, had := d.before.files[file]
	merged, there := d.attached.files[file]
	f, still := d.now.files[file]
	if had == there && was == merged {
		return nil
	}
	put, wrote := d.put[file]
	if d.put != nil && wrote == there && put == merged && wrote == still && put == f {
		if had {
			d.changes = append(d.changes, Change{Path: file, Mode: was.Mode, Blob: was.Blob})
		} else {
			d.remove(file)
		}
		return nil
	}
	text, err := d.now.shared(file)
	if err != nil {
		return err
	}
	out, err := undo(file, text)
	if err != nil {
		if errors.Is(err, ErrRefused) {
			return err
		}
		return refuse("%s: %w", file, err)
	}
	switch {
	// A file that connecting made and that holds nothing of the team's goes with Reel.
	case d.Bare && !had && still && empty(out):
		d.remove(file)
	case !bytes.Equal(out, text):
		d.write(d.now.files, file, out)
	}
	return nil
}

// empty says that a shared file holds only what Reel starts it with.
func empty(text []byte) bool {
	switch string(bytes.ReplaceAll(bytes.TrimSpace(text), []byte("\r"), nil)) {
	case "", "# Agent instructions", "{}", "{\n  \"mcpServers\": {}\n}", "{\"mcpServers\":{}}":
		return true
	}
	return false
}

// part is a marked part of a shared file at one of the commits.
func part(s side, file, begin, end string) (jigformat.Marked, error) {
	text, err := s.shared(file)
	if err != nil {
		return jigformat.Marked{}, err
	}
	return jigformat.FindSection(text, begin, end)
}

// ours finds Reel's part in the file as it is now, and asks when it is not the one Reel puts.
func (d *detaching) ours(file, begin, end string, text, kit []byte) (jigformat.Marked, error) {
	s, err := jigformat.FindSection(text, begin, end)
	if err != nil || !s.Found {
		return s, err
	}
	put, err := jigformat.FindSection(kit, begin, end)
	if err != nil {
		return s, err
	}
	if !bytes.Equal(put.Inside(), s.Inside()) {
		d.ask(file, "Reel's part is not as this Reel puts it", "", put.Inside(), s.Inside())
	}
	return s, nil
}

func (d *detaching) section(file string, text []byte) ([]byte, error) {
	jigs, err := part(d.before, file, jigformat.JigBegin, jigformat.JigEnd)
	if err != nil {
		return nil, err
	}
	if text == nil {
		d.Notes = append(d.Notes, file+" is gone, so Jig's section is not put back; `jig init` writes it anew.")
		return nil, nil
	}
	s, err := d.ours(file, ReelBegin, ReelEnd, text, section)
	if err != nil {
		return nil, err
	}
	back := likeOf(text, bytes.ReplaceAll(jigs.Whole, []byte("\r"), nil))
	if s.Found {
		// The end marker is a line of its own, though it was the last one before.
		if jigs.Found && len(s.Tail) > 0 && !bytes.HasSuffix(back, []byte("\n")) {
			back = slices.Concat(back, likeOf(text, []byte("\n")))
		}
		return slices.Concat(s.Head, back, s.Tail), nil
	}
	if !jigs.Found {
		return text, nil
	}
	d.Notes = append(d.Notes, "Reel's section is gone from "+file+", so Jig's is put at its end.")
	return after(text, back), nil
}

func (d *detaching) hooks(file string, text []byte) ([]byte, error) {
	was, err := d.before.shared(file)
	if err != nil {
		return nil, err
	}
	_, groups, err := cutHooks(was)
	if err != nil {
		return nil, err
	}
	if text == nil {
		text = []byte("{\n}\n")
	}
	_, there, err := cutHooks(text)
	if err != nil {
		return nil, err
	}
	for _, h := range groups {
		if slices.ContainsFunc(there, func(t hook) bool { return t.event == h.event && compact(t.group) == compact(h.group) }) {
			continue
		}
		if text, err = putHook(text, h); err != nil {
			return nil, err
		}
	}
	return text, nil
}

func (d *detaching) server(file string, text []byte) ([]byte, error) {
	if text == nil {
		return nil, nil
	}
	out, now, err := cutServer(text)
	if err == nil && now != nil && compact(now) != serverJSON {
		d.ask(file, "the server named reel is not the one Reel puts", "", []byte(serverJSON+"\n"), slices.Concat(now, []byte("\n")))
	}
	return out, err
}

func (d *detaching) codex(file string, text []byte) ([]byte, error) {
	s, err := d.ours(file, codexBegin, codexEnd, text, []byte(codexBlock))
	if err != nil {
		return nil, err
	}
	if err := errors.Join(noOther(s.Head), noOther(s.Tail)); err != nil {
		return nil, err
	}
	if !s.Found {
		return text, nil
	}
	// A key after the block belongs to Reel's table, and would go over to the one before.
	for line := range strings.Lines(string(s.Tail)) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			if line[0] != '[' {
				return nil, errors.New("keys follow Reel's block, under Reel's own table; move them to where they belong first")
			}
			break
		}
	}
	return slices.Concat(s.Head, s.Tail), nil
}
