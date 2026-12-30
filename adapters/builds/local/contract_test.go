package local

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand for a build: with childVar set it speaks the contract.
const childVar = "REEL_TEST_CONTRACT"

func TestMain(m *testing.M) {
	if mode := os.Getenv(childVar); mode != "" {
		speak(mode)
		return
	}
	if mode := os.Getenv(followedVar); mode != "" {
		os.Exit(follow(mode))
	}
	os.Exit(m.Run())
}

// speak is a build of another commit: it says more than this one knows, and says "ready".
func speak(mode string) {
	parent, ok := FromParent()
	if !ok {
		os.Exit(3)
	}
	if mode == "deaf" {
		select {}
	}
	// The program listens for this, as a build does.
	signal.Ignore(syscall.SIGTERM)
	unfit := ""
	if parent.Switching {
		unfit = "switching"
	}
	// A line with a field and a word nobody knows yet.
	_, _ = io.WriteString(parent.to, `{"v":2,"say":"hello","new":true}`+"\n")
	_ = parent.Send(Message{Say: SayReady, Event: 7, Unfit: unfit})
	for m := range parent.Said {
		if m.Say == SayStop {
			return
		}
		_ = parent.Send(Message{Say: "echo", Why: m.Say})
	}
	// The parent is gone.
}

func child(t *testing.T, mode string, switching bool) *Child {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(childVar, mode)
	c, err := Run(Start{Program: self, Switching: switching, Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Kill)
	return c
}

// The lines and names that cross from a parent to a build of another commit. A change that fails
// here would leave a newer build unable to start under an older parent.
func TestTheContractIsPinned(t *testing.T) {
	if ParentVar != "REEL_PARENT" || SwitchVar != "REEL_SWITCH" || fromFD != 3 || toFD != 4 || contract != 1 {
		t.Error(ParentVar, SwitchVar, fromFD, toFD, contract)
	}
	want := []string{"serve", "--data", "/d", "--port", "4747", "--assets", "/a", "--no-open"}
	if got := Args("/d", 4747, "/a", true); !slices.Equal(got, want) {
		t.Error(got)
	}
	for line, m := range map[string]Message{
		`{"v":1,"say":"ready","event":7,"unfit":"why"}`:     {V: 1, Say: SayReady, Event: 7, Unfit: "why"},
		`{"v":1,"say":"switch","commit":"abc","back":true}`: {V: 1, Say: SaySwitch, Commit: "abc", Back: true},
		`{"v":1,"say":"failed","commit":"abc","why":"it"}`:  {V: 1, Say: SayFailed, Commit: "abc", Why: "it"},
		`{"v":1,"say":"dismiss"}`:                           {V: 1, Say: SayDismiss},
		`{"v":1,"say":"work"}`:                              {V: 1, Say: SayWork},
		`{"v":1,"say":"stop"}`:                              {V: 1, Say: SayStop},
		`{"v":1,"say":"no","why":"it"}`:                     {V: 1, Say: SayNo, Why: "it"},
	} {
		got, err := json.Marshal(m)
		if err != nil || string(got) != line {
			t.Errorf("%s, want %s (%v)", got, line, err)
		}
		var back Message
		if err := json.Unmarshal([]byte(line), &back); err != nil || back != m {
			t.Errorf("%s reads as %+v (%v)", line, back, err)
		}
	}
}

func TestABuildIsSpokenWith(t *testing.T) {
	c := child(t, "speaks", true)
	ctx := context.Background()
	m, err := c.Ready(ctx, time.Minute)
	if err != nil || m.Event != 7 || m.Unfit != "switching" {
		t.Fatal(m, err)
	}
	if err := c.Send(Message{Say: SayWork}); err != nil {
		t.Fatal(err)
	}
	if got := <-c.Said; got.Say != "echo" || got.Why != SayWork {
		t.Fatal(got)
	}
	c.Stop(time.Minute)
	<-c.Done
	if code := c.Code(); code != 0 {
		t.Error(code)
	}
}

// The end of what a build reads says that its parent is gone.
func TestABuildLearnsThatItsParentIsGone(t *testing.T) {
	c := child(t, "speaks", false)
	if _, err := c.Ready(context.Background(), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.into.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done:
	case <-time.After(time.Minute):
		t.Fatal("it goes on")
	}
}

func TestABuildThatDoesNotAnswerIsKilled(t *testing.T) {
	c := child(t, "deaf", false)
	_, err := c.Ready(context.Background(), 200*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatal(err)
	}
	c.Stop(200 * time.Millisecond)
	select {
	case <-c.Done:
	default:
		t.Fatal("it runs")
	}
}
