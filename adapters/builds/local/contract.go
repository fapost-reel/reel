package local

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"sync"
	"syscall"
)

// The contract of the parent and a build it starts. The two may come from different commits, so it
// is small, only grows, and contract_test.go pins it. A build ignores what it does not know, and so
// does the parent.
//
// The parent runs the build's program with Args, sets ParentVar, and hands it two pipes: the build
// reads from descriptor 3 and writes to descriptor 4, one JSON object a line. The end of what it
// reads says that the parent is gone.
//
// From version 2 the first line the parent writes is the key of the page, so that an open tab stays
// signed in through a switch; it is empty for a trial. The v of "ready" tells the parent the build's
// version.
//
// From version 3 the parent goes back to the build before by itself when one falls over, which a
// build says to the person where its parent is older.
//
// From version 4 it goes back over a migration too where nothing was done since; the build gives the fingerprint of the records in
// "ready".
const (
	// ParentVar holds the version of the contract where the process was started by a parent.
	ParentVar = "REEL_PARENT"
	// SwitchVar is "1" where the start is a switch that is not confirmed: the copy made before a
	// migration is kept for the parent to put back.
	SwitchVar = "REEL_SWITCH"
	contract  = 4
	// KeyContract is the first version with the key of the page.
	KeyContract = 2
	// BackContract is the first version of a parent that goes back by itself also over a migration, where nothing was done since.
	BackContract = 4
	fromFD       = 3
	toFD         = 4
)

// What is said.
const (
	// SayReady: the build has migrated, serves and was checked. It does nothing more before SayWork.
	// Event is the number of the last event of its journal, Unfit why it cannot work, Settled what ReturnsByItself compares.
	SayReady = "ready"
	// SaySwitch asks for a switch to Commit, back to the previous build when Back.
	SaySwitch = "switch"
	// SayFailed records that Commit did not start on a copy of the records, with Why.
	SayFailed = "failed"
	// SayDismiss closes what stands of a failure.
	SayDismiss = "dismiss"
	// SayWork, from the parent: everything may begin.
	SayWork = "work"
	// SayStop, from the parent: end.
	SayStop = "stop"
	// SayNo, from the parent: what was asked is not done, with Why.
	SayNo = "no"
	// SayKey, from the parent, its first line from KeyContract: Key is that of the page, empty for a
	// trial.
	SayKey = "key"
)

// Message is one line of either side.
type Message struct {
	V      int    `json:"v"`
	Say    string `json:"say"`
	Commit string `json:"commit,omitempty"`
	Back   bool   `json:"back,omitempty"`
	Why    string `json:"why,omitempty"`
	Event  int64  `json:"event,omitempty"`
	Unfit  string `json:"unfit,omitempty"`
	// Settled, in "ready" of a switch, is the fingerprint of the records before any work, "" where it is not known.
	Settled string `json:"settled,omitempty"`
	// Key lets a browser in: a message that has it is never printed.
	Key string `json:"key,omitempty"`
}

// Args are those a parent runs a build's program with.
func Args(data string, port int, assets string, noOpen bool) []string {
	args := []string{"serve", "--data", data, "--port", strconv.Itoa(port)}
	if assets != "" {
		args = append(args, "--assets", assets)
	}
	if noOpen {
		args = append(args, "--no-open")
	}
	return args
}

// sender writes messages, one at a time.
type sender struct {
	mu sync.Mutex
	to io.Writer
}

func (s *sender) send(m Message) error {
	m.V = contract
	line, err := json.Marshal(m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.to.Write(append(line, '\n'))
	return err
}

// receive hands on what is read until it ends, and then closes the channel.
func receive(from io.Reader) <-chan Message {
	out := make(chan Message, 16)
	go func() {
		defer close(out)
		d := json.NewDecoder(from)
		for {
			var m Message
			if err := d.Decode(&m); err != nil {
				return
			}
			out <- m
		}
	}()
	return out
}

// Parent is a build's end of the contract.
type Parent struct {
	sender
	// Said is closed when the parent is gone.
	Said <-chan Message
	// Switching says that the start is a switch that is not confirmed.
	Switching bool
	// Key is that of the page, the same for each build of this parent; empty, the build makes one.
	Key string
	// Version is that of the contract the parent speaks.
	Version int
}

// Send says something to the parent.
func (p *Parent) Send(m Message) error { return p.send(m) }

// FromParent is the parent that started this process; ok is false when none did. It takes the
// variables out of the environment and keeps the pipes from every program this one starts.
func FromParent() (p *Parent, ok bool) {
	if os.Getenv(ParentVar) == "" {
		return nil, false
	}
	switching := os.Getenv(SwitchVar) == "1"
	// A version that cannot be read is zero: no line is waited for.
	version, _ := strconv.Atoi(os.Getenv(ParentVar))
	_ = os.Unsetenv(ParentVar)
	_ = os.Unsetenv(SwitchVar)
	syscall.CloseOnExec(fromFD)
	syscall.CloseOnExec(toFD)
	p = &Parent{Switching: switching, Version: version, Said: receive(os.NewFile(fromFD, "from the parent"))}
	p.to = os.NewFile(toFD, "to the parent")
	if version >= KeyContract {
		first := <-p.Said
		p.Key = first.Key
	}
	return p, true
}
