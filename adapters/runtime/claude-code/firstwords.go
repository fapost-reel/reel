package claudecode

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	// askedPipe is where the CLI tells the first message the person sent. It is a pipe that Reel holds
	// open: nothing of what a person types is written to the disk.
	askedPipe = "asked"
	// askedLimit is how much of that message is told, less than a pipe takes at once: the CLI never
	// waits for Reel to read it.
	askedLimit = 4096
	topicRunes = 80
)

// firstWords is Reel's end of the pipe.
type firstWords struct {
	mu    sync.Mutex
	fd    int
	open  bool
	told  []byte
	topic string
}

// listen lays the pipe in a state directory nothing runs in yet.
func (a *firstWords) listen(state string) error {
	path := filepath.Join(state, askedPipe)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return err
	}
	// Open for both ways, so that neither end waits for the other.
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fd, a.open = fd, true
	return nil
}

// words takes what has come and gives the topic, "" while the person said nothing.
func (a *firstWords) words() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.open {
		return a.topic
	}
	piece := make([]byte, askedLimit)
	for len(a.told) < askedLimit {
		n, err := syscall.Read(a.fd, piece[:askedLimit-len(a.told)])
		if n <= 0 || err != nil {
			break
		}
		a.told = append(a.told, piece[:n]...)
	}
	if len(a.told) == askedLimit || json.Valid(a.told) {
		a.topic = topicOf(a.told)
		a.shut()
	}
	return a.topic
}

func (a *firstWords) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.shut()
	a.topic = ""
}

func (a *firstWords) shut() {
	if a.open {
		_ = syscall.Close(a.fd)
	}
	a.open, a.told = false, nil
}

// topicOf is the beginning of the message in what the CLI told, which may be cut within it.
func topicOf(told []byte) string {
	_, rest, found := bytes.Cut(told, []byte(`"prompt":`))
	if !found {
		return ""
	}
	var prompt string
	if json.NewDecoder(bytes.NewReader(rest)).Decode(&prompt) != nil {
		// The cut may stand within a letter or its escape.
		for end := len(rest); end > max(0, len(rest)-12) && prompt == ""; end-- {
			_ = json.Unmarshal(append(bytes.Clone(rest[:end]), '"'), &prompt)
		}
	}
	// Before it is cut to a topic: a part of a key is not known for one.
	words := []rune(strings.Join(strings.Fields(string(artifacts.Redact([]byte(prompt)))), " "))
	if len(words) > topicRunes {
		return strings.TrimSpace(string(words[:topicRunes-1])) + "…"
	}
	return string(words)
}
