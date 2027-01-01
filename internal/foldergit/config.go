package foldergit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// carried are the settings of a repository git is given: each is data that says how its files and
// objects are to be read, and none names a program. Every other one, known or not, stays unread.
var carried = map[string]bool{
	"core.repositoryformatversion":  true,
	"core.filemode":                 true,
	"core.bare":                     true,
	"core.ignorecase":               true,
	"core.precomposeunicode":        true,
	"core.symlinks":                 true,
	"core.trustctime":               true,
	"core.checkstat":                true,
	"core.autocrlf":                 true,
	"core.eol":                      true,
	"core.safecrlf":                 true,
	"core.excludesfile":             true,
	"core.logallrefupdates":         true,
	"core.sharedrepository":         true,
	"core.sparsecheckout":           true,
	"core.sparsecheckoutcone":       true,
	"index.sparse":                  true,
	"extensions.noop":               true,
	"extensions.noop-v1":            true,
	"extensions.preciousobjects":    true,
	"extensions.objectformat":       true,
	"extensions.compatobjectformat": true,
	"extensions.refstorage":         true,
	"extensions.relativeworktrees":  true,
}

// setting is one line of a settings file; bare is a key without a value, which git reads as true.
type setting struct {
	key, value string
	bare       bool
}

// parsed keeps what git listed of a file's bytes, so that a repeated read starts no git.
var parsed = struct {
	sync.Mutex
	of map[[sha256.Size]byte][]setting
}{of: map[[sha256.Size]byte][]setting{}}

// listed are the settings a file holds, none when there is no file. Git parses the bytes from its
// input, outside every repository and following no include, so that nothing they name takes effect.
func listed(ctx context.Context, program, file string) ([]setting, error) {
	content, err := readSmall(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	parsed.Lock()
	known, there := parsed.of[sum]
	parsed.Unlock()
	if there {
		return known, nil
	}
	cmd := exec.CommandContext(ctx, program, "config", "--file", "-", "--no-includes", "-z", "--list")
	cmd.Dir, cmd.Env = "/", environment()
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(content), &stderr
	out, err := cmd.Output()
	if err != nil {
		// Not %w: the exit code is not that of the command the caller asked for.
		return nil, errors.Join(ctx.Err(), fmt.Errorf("the settings in %s cannot be read: %v: %s", file, err, bytes.TrimSpace(stderr.Bytes())))
	}
	var all []setting
	for item := range strings.SplitSeq(string(out), "\x00") {
		if item == "" {
			continue
		}
		key, value, found := strings.Cut(item, "\n")
		all = append(all, setting{key: key, value: value, bare: !found})
	}
	parsed.Lock()
	defer parsed.Unlock()
	if len(parsed.of) >= 256 {
		clear(parsed.of)
	}
	parsed.of[sum] = all
	return all, nil
}

func (s setting) no() bool {
	switch strings.ToLower(s.value) {
	case "false", "no", "off", "0", "":
		return !s.bare
	}
	return false
}

// Origin is the address of the remote "origin" of the repository at root, "" for none, without what an address
// says of who asks, which may hold a password. It is read as text: nothing the folder names is started.
func Origin(ctx context.Context, program, root string) (string, error) {
	at, err := Find(root)
	if err != nil {
		return "", err
	}
	own, err := listed(ctx, program, at.Common+"/config")
	if err != nil {
		return "", err
	}
	address, found := "", false
	for _, s := range own {
		switch {
		case s.key == "remote.origin.url" && !found:
			address, found = s.value, true
		// With these git goes elsewhere than the first address says.
		case s.key == "remote.origin.url", s.key == "remote.origin.pushurl", strings.HasPrefix(s.key, "url."),
			strings.HasPrefix(s.key, "include.") || strings.HasPrefix(s.key, "includeif."):
			return "", errHidden
		}
	}
	if strings.ContainsFunc(address, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", errHidden
	}
	return named(address)
}

// named is an address without who it says asks, with the host git goes to. Where the two cannot be told apart
// it is an error, never a guess.
func named(address string) (string, error) {
	if who := inURL.FindStringSubmatch(address); who != nil {
		rest := address[len(who[0]):]
		// Some programs end the host at one of these, others read on to the "@".
		if strings.ContainsAny(who[2], `?#\`) || strings.Contains(rest, "@") {
			return "", errHidden
		}
		return who[1] + rest, nil
	}
	// "user@host:path", whose host ends at the first colon. Anything else with a slash first is a path.
	host, path, ssh := strings.Cut(address, ":")
	if !ssh || strings.Contains(host, "/") {
		if ssh && strings.Contains(path, "@") {
			return "", errHidden
		}
		return address, nil
	}
	host = host[strings.LastIndex(host, "@")+1:]
	// "helper::address" starts a helper of git, which has an address of its own.
	if strings.HasPrefix(path, ":") && !strings.HasPrefix(host, "[") {
		return "", errHidden
	}
	if strings.Contains(path, "@") {
		// What follows looks like another host, or is a password: the host alone is shown.
		return host + ":…", nil
	}
	return host + ":" + path, nil
}

// inURL is who a URL says asks: the part before its host.
var inURL = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://)([^/]*@)?`)

var errHidden = errors.New("the address of origin does not say plainly which host it is")

// settingsOf are the settings git is given of a repository.
func settingsOf(ctx context.Context, program string, at Layout) ([]setting, error) {
	own, err := listed(ctx, program, at.Common+"/config")
	if err != nil {
		return nil, err
	}
	var kept []setting
	perWorktree := false
	for _, s := range own {
		switch {
		case s.key == "extensions.worktreeconfig":
			perWorktree = !s.no()
		// A partial clone is read as far as it holds: nothing is fetched for it.
		case s.key == "extensions.partialclone":
		case carried[s.key]:
			kept = append(kept, s)
		case strings.HasPrefix(s.key, "extensions."):
			return nil, fmt.Errorf("the repository at %s uses a form Reel does not know: %s", at.Common, s.key)
		}
	}
	// git keeps a sparse checkout's settings in the checkout's own file.
	if perWorktree {
		own, err := listed(ctx, program, at.Git+"/config.worktree")
		if err != nil {
			return nil, err
		}
		for _, s := range own {
			if carried[s.key] && !strings.HasPrefix(s.key, "extensions.") {
				kept = append(kept, s)
			}
		}
	}
	// Whether there is a folder of files is what was found, not what a file says.
	return append(kept, setting{key: "core.bare", value: fmt.Sprint(at.Top == "")}), nil
}

var escaped = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)

// written is the settings as a file of git's.
func written(all []setting) []byte {
	var b bytes.Buffer
	for _, s := range all {
		section, name, _ := strings.Cut(s.key, ".")
		fmt.Fprintf(&b, "[%s]\n\t%s", section, name)
		if !s.bare {
			fmt.Fprintf(&b, ` = "%s"`, escaped.Replace(s.value))
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}
