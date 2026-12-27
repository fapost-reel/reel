package claudecode_test

import (
	"bytes"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
)

// A real conversation tells whose turn it is: the person's once the agent has answered, the agent's
// while it works on what was typed, and the person's again.
func TestRealTalkSaysWhoseTurnItIs(t *testing.T) {
	r := newReal(t, "Nothing.")
	c, err := r.runtime.Talk(r.ctx, executors.Talk{
		Attempt: "dialog-real", Executor: executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: "haiku"},
		Tree: r.tree.Path, Instruction: []byte("Greet the person in five words and end your turn. Do exactly what they ask.\n"), ReadOnly: true,
	})
	r.must(err)
	var mu sync.Mutex
	var said bytes.Buffer
	go func() {
		piece := make([]byte, 4096)
		for {
			n, err := c.Read(piece)
			mu.Lock()
			said.Write(piece[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	defer func() { r.must(c.Close(r.ctx)) }()
	turns := func(waits bool, what string) {
		t.Helper()
		from := time.Now()
		for c.Waits() != waits {
			if time.Since(from) > 45*time.Second {
				mu.Lock()
				defer mu.Unlock()
				t.Fatalf("%s: it still waits %v after 45 s\n%q", what, !waits, said.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("%s: waits %v after %s", what, waits, time.Since(from).Round(100*time.Millisecond))
	}
	if c.Waits() {
		t.Error("it waits before it said anything")
	}
	turns(true, "greeted")
	_, err = io.WriteString(c, "Run the command: sleep 4. Then say done.")
	r.must(err)
	// The CLI takes an Enter that comes with the text for a line of a paste.
	time.Sleep(500 * time.Millisecond)
	_, err = io.WriteString(c, "\r")
	r.must(err)
	turns(false, "asked")
	if got := c.Topic(); got != "Run the command: sleep 4. Then say done." {
		t.Errorf("the topic is %q", got)
	}
	time.Sleep(time.Second)
	if c.Waits() {
		t.Error("it waits while it works")
	}
	turns(true, "answered")
	usd, known := c.Spent()
	t.Logf("spent $%.4f, known %v", usd, known)
}
