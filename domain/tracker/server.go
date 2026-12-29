package tracker

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Server is a program of a project's tracker that speaks the Model Context Protocol over its standard
// input and output: how it is started and what it reaches.
type Server struct {
	Command []string `yaml:"command,omitempty" json:"command"`
	// Hosts are the names it reaches on port 443.
	Hosts []string `yaml:"hosts,omitempty" json:"hosts"`
	// Reads are the places in the home directory it may read, such as its login. "~/" begins the person's
	// own.
	Reads []string `yaml:"reads,omitempty" json:"reads"`
}

// Unfit is what is wrong with a Server, and what to put right.
type Unfit string

func (u Unfit) Error() string { return string(u) }

func unfit(format string, args ...any) error { return Unfit(fmt.Sprintf(format, args...)) }

// The last label holds a letter, so that an address is no name.
var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]*[a-z][a-z0-9-]*$`)

func isHost(name string) bool {
	return len(name) <= 253 && hostName.MatchString(name) && net.ParseIP(name) == nil
}

var (
	addressParts = regexp.MustCompile(`^https://([^/:]+)(?::([1-9][0-9]{0,4}))?((?:/[A-Za-z0-9._~-]+)*)$`)
	wayUp        = regexp.MustCompile(`/\.\.?(/|$)`)
)

// CheckAddress says why a text is no address of a tracker's API. One address has one spelling, since a token is kept
// under it.
func CheckAddress(address string) error {
	parts := addressParts.FindStringSubmatch(address)
	if parts == nil || !isHost(parts[1]) || wayUp.MatchString(parts[3]) || len(address) > 300 {
		return unfit("%q: an address is https:// and the exact name of a host in lower case with a dot, then a port and a path where there are any, with no / at its end", address)
	}
	if port, _ := strconv.Atoi(parts[2]); port == 443 || port > 65535 {
		return unfit("%q: leave the port out where it is 443, and name none over 65535", address)
	}
	return nil
}

// Check says what of it as it is written cannot be taken.
func (s Server) Check() error {
	if err := program(s.Command); err != nil {
		return err
	}
	for _, host := range s.Hosts {
		if !isHost(host) {
			return unfit("hosts names %q: a host is its exact name in lower case with a dot, without a scheme, a port or *", host)
		}
	}
	for _, name := range s.Reads {
		rest, own := strings.CutPrefix(name, "~/")
		if !own && !filepath.IsAbs(name) || own && (rest == "" || strings.HasPrefix(rest, "/")) || filepath.Clean(name) != name ||
			own && (rest == ".." || strings.HasPrefix(rest, "../")) {
			return unfit("reads names %q: a path begins with / or ~/, has no . or .. and no closing /, and is not the home directory", name)
		}
	}
	return nil
}

// program refuses a first word that names a script of the repository, which would change without a
// person's new yes.
func program(command []string) error {
	if len(command) == 0 || command[0] == "" {
		return unfit("command is empty: write command: [program, argument]")
	}
	name := command[0]
	rooted := filepath.IsAbs(name) || strings.HasPrefix(name, "~/")
	if !rooted && (strings.Contains(name, "/") || strings.HasPrefix(name, "~")) || slices.Contains(strings.Split(name, "/"), "..") || name == "." {
		return unfit("command begins with %q: name a program of the PATH, or its path from / or ~/, without ..", name)
	}
	return nil
}

// Program is the real path of the program the command names. A bare name is looked for in the folders of
// path, a list as PATH is, and not on the daemon's own, which is whatever launchd gave it.
func (s Server) Program(home, path string) (string, error) {
	var places []string
	switch rest, own := strings.CutPrefix(s.Command[0], "~/"); {
	case own:
		places = []string{filepath.Join(home, rest)}
	case filepath.IsAbs(s.Command[0]):
		places = []string{s.Command[0]}
	default:
		for _, dir := range filepath.SplitList(path) {
			places = append(places, filepath.Join(dir, s.Command[0]))
		}
	}
	for _, path := range places {
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", errors.New("the server's program is not found")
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
func (s Server) Places(home, data, server string, closed []string) ([]string, error) {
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
	if name := s.Command[0]; filepath.IsAbs(name) {
		programs = append(programs, name)
	} else if rest, own := strings.CutPrefix(name, "~/"); own {
		programs = append(programs, filepath.Join(home, rest))
	}
	for _, path := range programs {
		if reason := why(path); reason != "" {
			return nil, unfit("command names %s, which %s: install the server outside it", s.Command[0], reason)
		}
	}
	var out []string
	for _, name := range s.Reads {
		written := name
		if rest, own := strings.CutPrefix(name, "~/"); own {
			written = filepath.Join(home, rest)
		}
		reason := why(written)
		real, err := filepath.EvalSymlinks(written)
		switch {
		case reason != "":
		case errors.Is(err, fs.ErrNotExist):
			return nil, unfit("reads names %s, which is not there: sign the server in, or take it out", name)
		case err != nil:
			return nil, unfit("reads names %s, which cannot be looked at: %v", name, err)
		default:
			reason = why(real)
		}
		if reason != "" {
			return nil, unfit("reads names %s, which %s: name the file or folder that holds the server's login alone", name, reason)
		}
		out = append(out, real)
	}
	return out, nil
}
