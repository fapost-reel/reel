package tracker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
)

// ErrInvalid reports a File that no issue can be read by. The message says what to put right.
var ErrInvalid = errors.New("the tracker's file cannot be used")

const maxTools = 20

var (
	toolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// The last label holds a letter, so that an address is no name.
	hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]*[a-z][a-z0-9-]*$`)
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalid, File, fmt.Sprintf(format, args...))
}

// Parse reads File.
func Parse(content []byte) (Config, error) {
	var c Config
	// Before anything whose message could quote the key.
	if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
		return c, invalid("it holds what looks like a secret (%s): take it out; the server gets its login from a file named in reads", strings.Join(kinds, ", "))
	}
	content = bytes.TrimPrefix(content, []byte("\ufeff"))
	doc := jigformat.ParseDocument(content)
	if !doc.HasFrontmatter() {
		return c, invalid("it has no front matter: begin it with --- and command and tools, and end that with ---")
	}
	// The CLI would put a variable of its environment in its place.
	if bytes.Contains(content[:len(content)-len(doc.Body())], []byte("${")) {
		return c, invalid("the front matter holds ${: write the value itself")
	}
	known := map[string]*[]string{"command": &c.Command, "tools": &c.Tools, "hosts": &c.Hosts, "reads": &c.Reads}
	seen := map[string]bool{}
	for _, key := range doc.Keys() {
		field, ok := known[key]
		switch {
		case !ok:
			return c, invalid("%s is no field of it: the fields are command, tools, hosts and reads", key)
		case seen[key]:
			return c, invalid("%s stands twice: keep one", key)
		}
		seen[key] = true
		items, ok := doc.List(key)
		if !ok {
			return c, invalid("%s is not a list: write %s: [a, b]", key, key)
		}
		for _, item := range items {
			if strings.ContainsFunc(item, func(r rune) bool { return !unicode.IsPrint(r) }) {
				return c, invalid("%s holds a control character: take it out", key)
			}
		}
		*field = items
	}
	if err := program(c.Command); err != nil {
		return c, err
	}
	if len(c.Tools) == 0 || len(c.Tools) > maxTools {
		return c, invalid("tools names %d tools: name the 1 to %d that read an issue", len(c.Tools), maxTools)
	}
	for _, name := range c.Tools {
		if !toolName.MatchString(name) {
			return c, invalid("tools names %q: a tool is 1 to 64 letters, digits, _ and -, and each is named, with no *", name)
		}
	}
	for _, host := range c.Hosts {
		if len(host) > 253 || !hostName.MatchString(host) || net.ParseIP(host) != nil {
			return c, invalid("hosts names %q: a host is its exact name in lower case with a dot, without a scheme, a port or *", host)
		}
	}
	for _, name := range c.Reads {
		rest, own := strings.CutPrefix(name, "~/")
		if !own && !filepath.IsAbs(name) || own && (rest == "" || strings.HasPrefix(rest, "/")) || filepath.Clean(name) != name ||
			own && (rest == ".." || strings.HasPrefix(rest, "../")) {
			return c, invalid("reads names %q: a path begins with / or ~/, has no . or .. and no closing /, and is not the home directory", name)
		}
	}
	if c.Instruction = strings.TrimSpace(string(doc.Body())); c.Instruction == "" {
		return c, invalid("it has no instruction: say below the front matter how an issue is read")
	}
	return c, nil
}

// program refuses a first word that names a script of the repository, which would change without a
// person's new yes.
func program(command []string) error {
	if len(command) == 0 || command[0] == "" {
		return invalid("command is empty: write command: [program, argument]")
	}
	name := command[0]
	rooted := filepath.IsAbs(name) || strings.HasPrefix(name, "~/")
	if !rooted && (strings.Contains(name, "/") || strings.HasPrefix(name, "~")) || slices.Contains(strings.Split(name, "/"), "..") || name == "." {
		return invalid("command begins with %q: name a program of the PATH, or its path from / or ~/, without ..", name)
	}
	return nil
}

// Digest names what a person allows: all but the instruction, which changes neither what runs nor
// what it reaches. Each word stands behind its length, so that no two sets read alike.
func (c Config) Digest() string {
	all := sha256.New()
	for _, list := range [][]string{c.Command, c.Tools, c.Hosts, c.Reads} {
		io.WriteString(all, strconv.Itoa(len(list))+";")
		for _, word := range list {
			fmt.Fprintf(all, "%d:%s", len(word), word)
		}
	}
	return hex.EncodeToString(all.Sum(nil))
}

// within reports whether a is b or lies in it. A Mac's disk folds case, so this does.
func within(a, b string) bool {
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	return a == b || strings.HasPrefix(a, strings.TrimSuffix(b, "/")+"/")
}

// resolve is a path with its links followed, as far as it is there.
func resolve(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	if above := filepath.Dir(path); above != path {
		return filepath.Join(resolve(above), filepath.Base(path))
	}
	return path
}

// Places are the real paths of Reads. It refuses one that would show the server the person's own
// keys and settings, Reel's data or a project: a path that is the home directory or holds it, that
// is, holds or lies in data, a login or setting of Claude Code, the Keychain or a place of closed,
// and one with .ai in or above it below home, where Jig keeps a file with a token. Each is checked
// as written and as its links lead, and a path that is not there is refused.
//
// server is the real path of the program the command names. It may lie in none of these places
// either: an agent that works in a project could put another program there, under the same yes.
func (c Config) Places(home, data, server string, closed []string) ([]string, error) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil, err
	}
	kept := append([]string{data, filepath.Join(home, "Library", "Keychains"), filepath.Join(home, ".claude"), filepath.Join(home, ".claude.json")}, closed...)
	for _, e := range entries {
		if strings.HasPrefix(strings.ToLower(e.Name()), ".claude") {
			kept = append(kept, filepath.Join(home, e.Name()))
		}
	}
	for _, path := range slices.Clone(kept) {
		kept = append(kept, resolve(path))
	}
	homes := []string{home, resolve(home)}
	why := func(path string) string {
		for _, home := range homes {
			if within(home, path) {
				return "is or holds your home directory"
			}
			// Anything named .claude in the home directory, there or not.
			if within(path, home) && len(path) > len(home) {
				first, _, _ := strings.Cut(strings.TrimPrefix(path[len(home):], "/"), "/")
				if strings.HasPrefix(strings.ToLower(first), ".claude") {
					return "is a place of Claude Code, with its login"
				}
			}
		}
		for _, other := range kept {
			if other != "" && (within(path, other) || within(other, path)) {
				return "is, holds or lies in " + other + ", which no server reads"
			}
		}
		for dir := path; !slices.ContainsFunc(homes, func(home string) bool { return strings.EqualFold(dir, home) }); dir = filepath.Dir(dir) {
			_, err := os.Lstat(filepath.Join(dir, ".ai"))
			// A file has nothing in it, so it has no .ai.
			if strings.EqualFold(filepath.Base(dir), ".ai") || !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
				return "is in or under a project with .ai, whose settings may hold a token"
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
		return ""
	}
	programs := []string{server}
	if name := c.Command[0]; filepath.IsAbs(name) {
		programs = append(programs, name)
	} else if rest, own := strings.CutPrefix(name, "~/"); own {
		programs = append(programs, filepath.Join(home, rest))
	}
	for _, path := range programs {
		if reason := why(path); reason != "" {
			return nil, invalid("command names %s, which %s: install the server outside it", c.Command[0], reason)
		}
	}
	var out []string
	for _, name := range c.Reads {
		written := name
		if rest, own := strings.CutPrefix(name, "~/"); own {
			written = filepath.Join(home, rest)
		}
		reason := why(written)
		real, err := filepath.EvalSymlinks(written)
		switch {
		case reason != "":
		case errors.Is(err, fs.ErrNotExist):
			return nil, invalid("reads names %s, which is not there: sign the server in, or take it out", name)
		case err != nil:
			return nil, invalid("reads names %s, which cannot be looked at: %v", name, err)
		default:
			reason = why(real)
		}
		if reason != "" {
			return nil, invalid("reads names %s, which %s: name the file or folder that holds the server's login alone", name, reason)
		}
		out = append(out, real)
	}
	return out, nil
}
