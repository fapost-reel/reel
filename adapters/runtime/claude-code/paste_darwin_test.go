package claudecode

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A pasted image is read by a command of the agent, inside the sandbox of the conversation.
func TestAPastedImageIsReadInTheSandbox(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, artifacts.Specification)
	f.runtime.Sandbox, f.runtime.home = seatbelt.New(), realDir(t)
	// The agent stands in for the CLI: it prints whatever file is typed to it.
	stub(t, f.runtime.Program, "#!/bin/sh\necho ready\nwhile read -r path; do /bin/cat \"$path\"; echo; done\n")
	c, err := f.runtime.Talk(context.Background(), executors.Talk{
		Attempt: "dialog-PASTE", Executor: f.request.Executor, Tree: f.request.Tree, Instruction: []byte("# A conversation\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	said := &screen{}
	read := make(chan struct{})
	go func() {
		defer close(read)
		buffer := make([]byte, 4096)
		for {
			n, err := c.Read(buffer)
			_, _ = said.Write(buffer[:n])
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		if err := c.Close(context.Background()); err != nil {
			t.Error(err)
		}
		<-read
	})
	path, err := c.Paste([]byte("\x89PNG\r\n\x1a\nthe-lighthouse"))
	if err != nil {
		t.Fatal(err)
	}
	await(t, said, "ready")
	if _, err := c.Write([]byte(path + "\r")); err != nil {
		t.Fatal(err)
	}
	// The terminal echoes the path, never the bytes of the file.
	await(t, said, "the-lighthouse")
}

func await(t *testing.T, said *screen, want string) {
	t.Helper()
	for deadline := time.Now().Add(patience); !strings.Contains(said.since(0), want); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%q was not said: %q", want, said.since(0))
		}
	}
}

// The real CLI attaches the image whose path is pasted into its terminal, also where the data folder
// has a space in its name, as the person's has.
func TestTheCLIAttachesAPastedImage(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	data := filepath.Join(l.data, "Application Support")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	l.run.runtime.Data, l.data = data, data
	attempt := "dialog-PASTED"
	l.answers(l.reads(attempt))
	talk := l.talk(executors.Talk{
		Attempt: attempt, Executor: l.run.request.Executor, Tree: l.run.request.Tree, Instruction: []byte("# A conversation\n"),
	})
	talk.next("the start")
	talk.next("after the instruction")

	var picture bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := range 8 {
		img.Set(x, x, color.RGBA{R: 200, A: 255})
	}
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	path, err := talk.Paste(picture.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	// As xterm's paste() sends it: a bracketed paste.
	time.Sleep(time.Second)
	if _, err := talk.Write([]byte("\x1b[200~" + path + "\x1b[201~")); err != nil {
		t.Fatal(err)
	}
	talk.say(" describe it")
	body := talk.next("after the paste")
	if !strings.Contains(body.messages, `"type":"image"`) || !strings.Contains(body.messages, "image/png") {
		t.Errorf("no image went to the model: %.2000s\n%s", body.messages, talk.said.since(0))
	}
}
