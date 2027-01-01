package seatbelt

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/workspace"
)

// plainID is what an attempt's id may be: it goes into the name of the mark.
var plainID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// fileName is what a sealed name may be: it goes into the profile's text.
var fileName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

const (
	markPrefix = "reel.attempt."
	// nobody is a name no profile allows: a process allowed the mark and not this one is ours.
	nobody = "reel.nobody"
)

// devices closes /dev but for what tools need: another terminal of the person's, opened by its
// name, gives away what is typed there. A command has no terminal of its own, so no /dev/tty.
// The writes to /dev/fd are descriptors it holds already, opened again as scripts do with
// /dev/stderr.
const devices = `(deny file-read-data file-write-data (subpath "/dev"))
(allow file-read-data (literal "/dev") (literal "/dev/null") (literal "/dev/zero")
  (literal "/dev/random") (literal "/dev/urandom") (literal "/dev/dtracehelper")
  (subpath "/dev/fd") (literal "/dev/stdin") (literal "/dev/stdout") (literal "/dev/stderr"))
(allow file-write-data (literal "/dev/null") (literal "/dev/dtracehelper")
  (subpath "/dev/fd") (literal "/dev/stdout") (literal "/dev/stderr"))
`

// head is the part of every profile. It starts open, because an agent CLI needs much of the system,
// and takes away. Of rules that match, the last one wins.
const head = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "TREE")) (subpath (param "STATE"))
  (literal "/dev/null") (literal "/dev/dtracehelper"))
(deny file-write-unlink (literal (param "TREE")) (literal (param "STATE")))
; All of .git: a node that writes any of it makes git outside run its programs.
(deny file-write* (subpath (param "GIT")))
(deny file-read-data (subpath "/Users") (subpath "/Volumes") (subpath "/private/tmp")
  (subpath "/private/var/tmp") (subpath "/private/var/folders"))
; The databases, dumps and logs of what Homebrew runs, but for brew's own records and the cache of
; fonts. Before the allowances below: a tree may lie in it.
(deny file-read-data (subpath "/opt/homebrew/var") (subpath "/usr/local/var"))
(allow file-read-data (subpath "/opt/homebrew/var/homebrew") (subpath "/opt/homebrew/var/cache/fontconfig")
  (subpath "/usr/local/var/homebrew") (subpath "/usr/local/var/cache/fontconfig"))
(allow file-read-data (literal "/Users") (subpath (param "TREE")) (subpath (param "STATE")))
; Services work outside the sandbox for whoever asks, so each way to them is closed.
(deny user-preference-write)
(deny job-creation)
(deny lsopen)
(deny appleevent-send)
(deny mach-register)
(deny mach-lookup)
(allow mach-lookup
  (global-name "com.apple.system.opendirectoryd.libinfo")
  (global-name "com.apple.system.opendirectoryd.membership")
  (global-name "com.apple.system.logger")
  (global-name "com.apple.system.notification_center")
  (global-name "com.apple.logd")
  (global-name (param "MARK")))
(deny signal)
(allow signal (target same-sandbox))
; A debugger attached to a process outside runs anything there and reads its memory. The rule holds
; between two sandboxes of separate sandbox-exec runs too.
(deny mach-priv-task-port)
(allow mach-priv-task-port (target same-sandbox))
; ptrace(PT_ATTACHEXC) attaches to and kills others' processes; mach-priv-task-port does not cover it.
(deny system-debug)
(allow system-debug (target same-sandbox))
`

// network closes all of it; the proxy of a command that has one is allowed after it.
const network = "(deny network*)\n"

// loopback stands in its place for a command that reaches this machine's ports, to listen and to
// connect. It is one denial of all else rather than an allowance after network: a port denied after
// such an allowance stays open for some ports and not others. A node can only listen under a rule
// this wide, so a server on every address answers in the network.
const loopback = `(deny network* (require-not (remote ip "localhost:*")))
(allow network-bind network-inbound (local ip "localhost:*"))
`

// shut closes one port after loopback, both ways.
const shut = `(deny network-bind network-inbound (local ip "*:%[1]d"))
(deny network-outbound (remote ip "*:%[1]d"))
`

// tool opens one folder of a tool in the home folder and closes in it again what may hold a login. The
// ban stands after the allowance, for of rules that match the last one wins, and reaches no further than
// the folder. The kernel matches the path a file really has, so no link leads round it.
const tool = `(allow file-read-data (subpath %[1]s))
(deny file-read-data (require-all (subpath %[1]s) (regex #"/(` + logins + `)(/|$)")))
`

// logins are the names a login is kept under, of a file or of a folder with all in it.
const logins = `\.npmrc|npmrc|\.yarnrc|\.yarnrc\.yml|\.netrc|_netrc|\.pypirc|pip\.conf|\.git-credentials|` +
	`credentials\.toml|credentials\.json|\.env|\.env\.[^/]*|\.[^/]*_history|[^/]*\.keychain|[^/]*\.keychain-db|` +
	`\.ssh|\.aws|\.gnupg|\.kube|\.docker|\.config`

// sealed closes the files of a name.
const sealed = `(deny file-write* (regex #"/%s$"))
`

// unpacked lets an install take such files away again where packages lie, which bring them too. It is
// for the tree and the state directory alone, and never for .git.
const unpacked = `(allow file-write-unlink (require-all (regex #"/%s$") (regex #"/(node_modules|vendor)/")
  (require-any (subpath (param "TREE")) (subpath (param "STATE"))) (require-not (subpath (param "GIT")))))
`

// packages is a folder where packages lie, in a path.
var packages = regexp.MustCompile(`(?i)/(node_modules|vendor)(/|$)`)

// profile is the text of the limits' profile and the -D arguments it reads. A path is never part of
// the text.
func profile(l workspace.Limits) (string, []string, error) {
	if !plainID.MatchString(l.Attempt) {
		return "", nil, fmt.Errorf("seatbelt: %q is not an attempt id", l.Attempt)
	}
	for _, path := range slices.Concat([]string{l.Tree, l.State}, l.Read, l.Tools, l.Sockets) {
		if err := real(path); err != nil {
			return "", nil, err
		}
	}
	// An allowance must not stand before a denial of the loopback profile that has to hold.
	if l.Loopback && len(l.Sockets) > 0 {
		return "", nil, errors.New("seatbelt: a command that reaches the loopback gets no sockets")
	}
	// A tool's folder holds a tool. One with the node's own folders in it is somebody's home, or more.
	for _, path := range l.Tools {
		if holds(path, l.Tree) || holds(path, l.State) {
			return "", nil, fmt.Errorf("seatbelt: %s is not the folder of a tool", path)
		}
	}
	git := filepath.Join(l.Tree, ".git")
	// A .git that is a file or a link leads elsewhere, where the rule on this name does not reach.
	if info, err := os.Lstat(git); err == nil && !info.IsDir() {
		return "", nil, fmt.Errorf("seatbelt: %s is not a directory", git)
	}
	var text strings.Builder
	var params []string
	text.WriteString(head)
	text.WriteString(devices)
	if !l.Loopback {
		text.WriteString(network)
	} else {
		text.WriteString(loopback)
		for _, port := range l.Closed {
			if port < 1 || port > 65535 {
				return "", nil, fmt.Errorf("seatbelt: %d is not a port", port)
			}
			fmt.Fprintf(&text, shut, port)
		}
	}
	define := func(name, value string) string {
		params = append(params, "-D", name+"="+value)
		return `(param "` + name + `")`
	}
	define("TREE", l.Tree)
	// After the denial of the network, which they are the only unix sockets to pass.
	for i, path := range l.Sockets {
		fmt.Fprintf(&text, "(allow network-outbound (remote unix-socket (path-literal %s)))\n", define(fmt.Sprint("SOCKET", i), path))
	}
	define("STATE", l.State)
	define("GIT", git)
	define("MARK", markPrefix+l.Attempt)
	for i, path := range l.Read {
		fmt.Fprintf(&text, "(allow file-read-data (subpath %s))\n", define(fmt.Sprint("READ", i), path))
	}
	for i, path := range l.Tools {
		fmt.Fprintf(&text, tool, define(fmt.Sprint("TOOL", i), path))
	}
	// Before the rules of Hidden and Frozen, which hold over what this allows.
	// Seatbelt folds the case of letters in a regex, as the disk of a Mac does in a name.
	for _, name := range l.Sealed {
		if !fileName.MatchString(name) {
			return "", nil, fmt.Errorf("seatbelt: %q is not the name of a file", name)
		}
		extension := ""
		if strings.HasSuffix(name, ".") {
			extension = "[^/.]+"
		}
		pattern := regexp.QuoteMeta(name) + extension
		fmt.Fprintf(&text, sealed, pattern)
		// Below a folder of that name every path would pass for a package's.
		if !packages.MatchString(l.Tree) && !packages.MatchString(l.State) {
			fmt.Fprintf(&text, unpacked, pattern)
		}
	}
	var above []string
	for i, rule := range []struct {
		paths []string
		deny  string
	}{{l.Hidden, "file-read-data file-read-xattr file-write*"}, {l.Frozen, "file-write*"}} {
		for j, path := range rule.paths {
			inside, err := inTree(l.Tree, path)
			if err != nil {
				return "", nil, err
			}
			fmt.Fprintf(&text, "(deny %s (subpath %s))\n", rule.deny, define(fmt.Sprintf("CLOSED%d_%d", i, j), inside))
			// Moving a directory above would give the path a new name, which no rule covers.
			for dir := filepath.Dir(inside); dir != l.Tree; dir = filepath.Dir(dir) {
				above = append(above, dir)
			}
		}
	}
	for i, path := range l.Links {
		dir := l.Tree
		if filepath.Dir(path) != "." {
			var err error
			if dir, err = inTree(l.Tree, filepath.Dir(path)); err != nil {
				return "", nil, err
			}
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return "", nil, fmt.Errorf("seatbelt: %q is not a path inside the tree", path)
		}
		fmt.Fprintf(&text, "(deny file-write* (literal %s))\n", define(fmt.Sprint("LINK", i), filepath.Join(dir, filepath.Base(path))))
		for ; dir != l.Tree; dir = filepath.Dir(dir) {
			above = append(above, dir)
		}
	}
	slices.Sort(above)
	for i, dir := range slices.Compact(above) {
		fmt.Fprintf(&text, "(deny file-write-unlink (literal %s))\n", define(fmt.Sprint("ABOVE", i), dir))
	}
	return text.String(), params, nil
}

// holds says whether a clean path is dir or lies in it.
func holds(dir, path string) bool {
	in, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(in)
}

// real refuses a path the kernel would know by another name: the rules would miss it.
func real(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if !filepath.IsAbs(path) || err != nil || resolved != path {
		return fmt.Errorf("seatbelt: %q is not an absolute real path", path)
	}
	return nil
}

// inTree joins a relative path to the tree, and refuses one that leaves it or passes a link.
func inTree(tree, relative string) (string, error) {
	clean := filepath.Clean(relative)
	if !filepath.IsLocal(relative) || clean == "." {
		return "", fmt.Errorf("seatbelt: %q is not a path inside the tree", relative)
	}
	path := tree
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("seatbelt: %w", err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("seatbelt: %q goes through a link", relative)
		}
	}
	return path, nil
}
