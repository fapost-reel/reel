// Package packages reads the lock of a package manager as data: what it brings and from where, whether Reel
// may install it, whether a folder holds it already, and how two locks differ. It installs nothing, runs
// nothing and asks nobody. What it does not understand is a refusal or a change, never passed over.
package packages

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// maxBytes bounds a file of the project and the record of a folder, maxDepth the levels of its JSON and
// maxPlace the length of a place in the lock.
const (
	maxBytes = 50 << 20
	maxDepth = 200
	maxPlace = 1024
)

var (
	// ErrNoLock is a project without the manager's lock.
	ErrNoLock = errors.New("packages: the project has no lock")
	// ErrUnreadable is a lock, a manifest or a record Reel cannot tell the content of: what it brings is
	// unknown, which is never the same as nothing.
	ErrUnreadable = errors.New("packages: cannot be read")
	// errUnread is a Lock{} asked about: it was never read, or could not be.
	errUnread = errors.New("packages: no lock was read")
)

// Lock is a lock with the manifests beside it. A lock Reel refuses still lists its packages.
type Lock struct {
	Packages []Package
	// Refused is why Reel does not install the lock. Ask Refusal, which knows of Missing too.
	Refused []string
	// Missing are the packages asked for that the lock does not hold, or holds for another request.
	Missing []string
	// Claimed are, as the lock writes them, the places of packages that the lock says lie in the archive of another: no hash pins them, and
	// where the archive has none npm fetches one from the registry. Refusal and Installed cannot tell. Whoever
	// installs looks for each in the archive, and takes no lock for safe before.
	Claimed []string
	// Scripts are the project's own that an installation would have run, by folder and event.
	Scripts []string
	// LegacyPeers says that the project's .npmrc asks for legacy-peer-deps, Ignored names what else of
	// it has no effect: names of options or numbers of lines, never a value.
	LegacyPeers bool
	Ignored     []string

	// folders are the project's own places in the lock, rest what it holds beside packages. A lock that
	// was read always has both.
	folders map[string]bool
	rest    map[string]any
}

// Package is one package of a lock. Its texts are the lock's own and trusted by nobody: whoever shows one
// escapes it.
type Package struct {
	// Place is the folder it goes to.
	Place string
	// Name is what the package is called where it comes from, Alias what the project calls it if not that.
	Name, Alias string
	Version     string
	// Source is where it comes from, without the keys an address may hold.
	Source string
	// Optional packages may be absent from a folder that holds the lock.
	Optional bool
	// Script says that the lock names an install script. A lock may keep silent about one.
	Script bool

	entry            map[string]any
	address, content string
	link, bundled    bool
}

// Refusal is nil when Reel may install the lock, if each of Claimed is found where the lock claims it.
func (l Lock) Refusal() error {
	if l.rest == nil {
		return errUnread
	}
	why := slices.Clone(l.Refused)
	if len(l.Missing) > 0 {
		why = append(why, "the lock does not hold what is asked for: "+strings.Join(l.Missing, ", "))
	}
	if len(why) > 0 {
		return errors.New(strings.Join(why, "; "))
	}
	return nil
}

func (l *Lock) refuse(why string, args ...any) {
	l.Refused = append(l.Refused, fmt.Sprintf(why, args...))
}

// project is the folder of a commit that holds the lock. Its file system says of every entry what it is, a
// symbolic link included.
type project struct {
	files fs.FS
	// seen are the folders looked into, their entries by name without its case.
	seen map[string]map[string][]fs.DirEntry
}

// folded is a name as a Mac compares it.
func folded(name string) string { return strings.ToLower(strings.ToUpper(name)) }

// read gives a plain file. A name that differs in case alone is refused: a Mac would take it for the same.
func (p project) read(name string) ([]byte, error) {
	dir, parts := ".", strings.Split(name, "/")
	for i, part := range parts {
		entry, err := p.entry(dir, part)
		if err != nil {
			return nil, err
		}
		info, err := entry.Info()
		last := i == len(parts)-1
		if err != nil || last && !entry.Type().IsRegular() || !last && !entry.IsDir() || last && info.Size() > maxBytes {
			return nil, fmt.Errorf("%w: %s is not a plain file of the project, or too large", ErrUnreadable, shown(name))
		}
		dir = path.Join(dir, part)
	}
	return fs.ReadFile(p.files, dir)
}

// entry finds a name in a folder as a Mac does, whatever its case, and takes it only as it is written.
func (p project) entry(dir, name string) (fs.DirEntry, error) {
	if p.seen[dir] == nil {
		list, err := fs.ReadDir(p.files, dir)
		if err != nil {
			return nil, err
		}
		p.seen[dir] = map[string][]fs.DirEntry{}
		for _, e := range list {
			p.seen[dir][folded(e.Name())] = append(p.seen[dir][folded(e.Name())], e)
		}
	}
	entries := p.seen[dir][folded(name)]
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s: %w", shown(path.Join(dir, name)), fs.ErrNotExist)
	}
	if len(entries) > 1 || entries[0].Name() != name {
		return nil, fmt.Errorf("%w: %s is there under another case", ErrUnreadable, shown(path.Join(dir, name)))
	}
	return entries[0], nil
}

// holds reports whether a folder has the name, in any case.
func (p project) holds(dir, name string) bool {
	_, err := p.entry(dir, name)
	return !errors.Is(err, fs.ErrNotExist)
}

// object reads a JSON file of the project.
func (p project) object(name string) (map[string]any, error) {
	b, err := p.read(name)
	if err != nil {
		return nil, err
	}
	out, err := object(b)
	if err != nil {
		err = fmt.Errorf("%s: %w", shown(name), err)
	}
	return out, err
}

var plain = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@/._+~#-]*$`)

// shown is text of a lock as a person may be shown it.
func shown(s string) string {
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	if plain.MatchString(s) {
		return s
	}
	return fmt.Sprintf("%+q", s)
}

var host = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)

// address is where a foreign address leads: the host alone, since a path may hold a key too.
func address(raw string) string {
	if u, err := url.Parse(raw); err == nil && host.MatchString(u.Host) {
		return u.Scheme + "://" + u.Host
	}
	return "an address Reel does not read"
}
