package macos

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/notices"
)

// built holds what make build compiles of program/ and icon/; a plain go build has neither.
//
//go:embed program/Info.plist all:built
var shipped embed.FS

// Notices shows notifications through a small program of Reel's own, installed into Dir.
type Notices struct {
	// Dir is Reel's own folder for the program, in its data directory.
	Dir string
	// Set only by tests: what is shipped, what stands for open and codesign, and how long an answer is
	// waited for.
	files      fs.FS
	open, sign string
	bound      time.Duration

	mu sync.Mutex
}

var _ notices.Desktop = (*Notices)(nil)

const (
	openTool, signTool = "/usr/bin/open", "/usr/bin/codesign"
	// shownWithin is how long the program is waited for. It ends itself sooner, but for one that waits
	// for the person's answer to macOS: that one stays without Reel, or the question goes with it.
	shownWithin = 30 * time.Second
	// The words the page shows for a notification that was not shown.
	notBuilt = "Reel was built without its notification program: build it with make build"
	notAllow = "macOS does not allow Reel to show notifications: allow them in System Settings, Notifications"
	saidNone = "the notification program did not say whether macOS showed it"
	asksYou  = "macOS asks whether Reel may show notifications: allow them in its window or in System Settings, Notifications"
)

// installed are the files of the program: where each is in what is shipped and where it goes in Reel.app.
var installed = []struct {
	from, to string
	mode     os.FileMode
}{
	{"program/Info.plist", "Contents/Info.plist", 0o600},
	{"built/Reel", "Contents/MacOS/Reel", 0o700},
	{"built/Reel.icns", "Contents/Resources/Reel.icns", 0o600},
}

// Show shows one notification. Its text goes to the program in one argument, in base64, which can be
// read neither as an option of open nor by a shell, of which there is none.
func (n *Notices) Show(ctx context.Context, a notices.Alert) notices.Ended {
	failed := func(why string) notices.Ended { return notices.Ended{Outcome: notices.Failed, Why: why} }
	unknown := notices.Ended{Outcome: notices.Unknown, Why: saidNone}
	if ctx.Err() != nil {
		return failed("Reel stopped before it was shown")
	}
	app, err := n.install(ctx)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return failed(notBuilt)
	case err != nil:
		return failed("the notification program cannot be installed: " + notices.OneLine(err.Error(), ""))
	}
	if !local(a.URL) {
		a.URL = ""
	}
	asked, err := json.Marshal(map[string]string{"title": a.Title, "body": a.Body, "url": a.URL})
	if err != nil {
		return failed("the notification cannot be written")
	}
	answer, err := os.CreateTemp(n.Dir, "answer-*")
	if err != nil {
		return failed("the notification program cannot be given a file to answer in")
	}
	_ = answer.Close()
	defer func() { _ = os.Remove(answer.Name()) }()

	bound := n.bound
	if bound <= 0 {
		bound = shownWithin
	}
	asking, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	// A new instance each time, waited for, its output in the file: LaunchServices starts it, so that
	// macOS takes the notification for Reel's own.
	cmd := exec.CommandContext(asking, orElse(n.open, openTool), "-n", "-W", "--stdout", answer.Name(), app, "--args", base64.StdEncoding.EncodeToString(asked))
	cmd.WaitDelay = waitDelay
	err = cmd.Run()
	late := asking.Err() != nil
	if err != nil && !late {
		return failed("macOS could not start the notification program")
	}
	said, err := os.ReadFile(answer.Name())
	if err != nil {
		return unknown
	}
	// The last line stands: "asks" comes before what the person then answered.
	line := strings.TrimSpace(string(said[:min(len(said), 1024)]))
	line = line[strings.LastIndexByte(line, '\n')+1:]
	switch why, refused := strings.CutPrefix(line, "failed: "); {
	case line == "shown":
		return notices.Ended{Outcome: notices.Sent}
	case line == "asks":
		return notices.Ended{Outcome: notices.Unknown, Why: asksYou}
	case line == "denied":
		return failed(notAllow)
	case refused:
		return failed("macOS did not show it: " + notices.OneLine(why, ""))
	}
	return unknown
}

// local says whether an address is Reel's own page on this Mac. The program checks it again.
func local(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || strings.HasSuffix(host, ".localhost")
}

func orElse(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// install puts the program into Dir and signs it, when what is there is not what this Reel ships. The
// digest is written last, so that a half made one is made again.
func (n *Notices) install(ctx context.Context) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !filepath.IsAbs(n.Dir) {
		return "", errors.New("there is no folder for it")
	}
	files := n.files
	if files == nil {
		files = shipped
	}
	sum := sha256.New()
	content := make([][]byte, len(installed))
	for i, f := range installed {
		b, err := fs.ReadFile(files, f.from)
		if err != nil {
			return "", err
		}
		content[i] = b
		_, _ = fmt.Fprintf(sum, "%s %d\n", f.to, len(b))
		_, _ = sum.Write(b)
	}
	app := filepath.Join(n.Dir, "Reel.app")
	mark, digest := filepath.Join(n.Dir, "digest"), hex.EncodeToString(sum.Sum(nil))
	if have, err := os.ReadFile(mark); err == nil && string(have) == digest {
		if _, err := os.Stat(filepath.Join(app, installed[1].to)); err == nil {
			return app, nil
		}
	}
	for i, f := range installed {
		path := filepath.Join(app, f.to)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", err
		}
		// A new file, not a new content of the old one: macOS keeps what it knew of a signed program.
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err := os.WriteFile(path, content[i], f.mode); err != nil {
			return "", err
		}
	}
	signing, cancel := context.WithTimeout(ctx, shownWithin)
	defer cancel()
	cmd := exec.CommandContext(signing, orElse(n.sign, signTool), "--force", "--sign", "-", app)
	cmd.WaitDelay = waitDelay
	if err := cmd.Run(); err != nil {
		return "", errors.New("codesign failed")
	}
	return app, os.WriteFile(mark, []byte(digest), 0o600)
}
