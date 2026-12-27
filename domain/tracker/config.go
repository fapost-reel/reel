package tracker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
)

// ErrInvalid reports a File that no issue can be read by. The message says what to put right.
var ErrInvalid = errors.New("the tracker's file cannot be used")

const maxTools = 20

var toolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %w", ErrInvalid, File, fmt.Errorf(format, args...))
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
	if err := c.server().Check(); err != nil {
		return c, invalid("%w", err)
	}
	if len(c.Tools) == 0 || len(c.Tools) > maxTools {
		return c, invalid("tools names %d tools: name the 1 to %d that read an issue", len(c.Tools), maxTools)
	}
	for _, name := range c.Tools {
		if !toolName.MatchString(name) {
			return c, invalid("tools names %q: a tool is 1 to 64 letters, digits, _ and -, and each is named, with no *", name)
		}
	}
	if c.Instruction = strings.TrimSpace(string(doc.Body())); c.Instruction == "" {
		return c, invalid("it has no instruction: say below the front matter how an issue is read")
	}
	return c, nil
}

func (c Config) server() Server { return Server{Command: c.Command, Hosts: c.Hosts, Reads: c.Reads} }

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

// Program is where the server's program is, as that of a Server.
func (c Config) Program(home, path string) (string, error) { return c.server().Program(home, path) }

// Places are the real paths of Reads, as those of a Server.
func (c Config) Places(home, data, server string, closed []string) ([]string, error) {
	places, err := c.server().Places(home, data, server, closed)
	var unfit Unfit
	if errors.As(err, &unfit) {
		return nil, invalid("%w", err)
	}
	return places, err
}
