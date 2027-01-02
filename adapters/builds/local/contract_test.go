package local

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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
	if mode == "old" {
		asOfVersionOne()
		return
	}
	parent, ok := FromParent()
	if !ok {
		os.Exit(3)
	}
	if mode == "deaf" {
		select {}
	}
	if mode == "keyed" || mode == "inherits" {
		keyed(parent, mode)
		return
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

// asOfVersionOne is a build of before the key: it reads and writes the lines itself, says "ready"
// with its version and passes over every word it does not know.
func asOfVersionOne() {
	_, _ = os.NewFile(toFD, "to the parent").Write([]byte(`{"v":1,"say":"ready"}` + "\n"))
	d := json.NewDecoder(os.NewFile(fromFD, "from the parent"))
	for {
		var m struct{ Say string }
		if d.Decode(&m) != nil || m.Say == "stop" {
			return
		}
	}
}

// keyed says in "ready" which key it has, in Unfit where else the key can be read.
func keyed(parent *Parent, mode string) {
	ready := Message{Say: SayReady, Why: parent.Key, Event: int64(parent.Version)}
	if parent.Key != "" && strings.Contains(strings.Join(append(os.Environ(), os.Args...), " "), parent.Key) {
		ready.Unfit = "the key is in the arguments or the environment"
	}
	if mode == "inherits" {
		// A program the build starts finds neither of the two pipes.
		out, err := exec.Command("/bin/sh", "-c", "(: <&3) 2>/dev/null && printf 3; (: >&4) 2>/dev/null && printf 4; :").Output()
		ready.Unfit = string(out)
		if err != nil {
			ready.Unfit = err.Error()
		}
	}
	fmt.Println("reel: a build started")
	_ = parent.Send(ready)
	for m := range parent.Said {
		if m.Say == SayStop {
			return
		}
	}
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
	if ParentVar != "REEL_PARENT" || SwitchVar != "REEL_SWITCH" || fromFD != 3 || toFD != 4 || contract != 4 || KeyContract != 2 || BackContract != 4 || SayKey != "key" {
		t.Error(ParentVar, SwitchVar, fromFD, toFD, contract, KeyContract, BackContract, SayKey)
	}
	want := []string{"serve", "--data", "/d", "--port", "4747", "--assets", "/a", "--no-open"}
	if got := Args("/d", 4747, "/a", true); !slices.Equal(got, want) {
		t.Error(got)
	}
	for line, m := range map[string]Message{
		`{"v":1,"say":"ready","event":7,"unfit":"why"}`:     {V: 1, Say: SayReady, Event: 7, Unfit: "why"},
		`{"v":4,"say":"ready","settled":"f1"}`:              {V: 4, Say: SayReady, Settled: "f1"},
		`{"v":1,"say":"switch","commit":"abc","back":true}`: {V: 1, Say: SaySwitch, Commit: "abc", Back: true},
		`{"v":1,"say":"failed","commit":"abc","why":"it"}`:  {V: 1, Say: SayFailed, Commit: "abc", Why: "it"},
		`{"v":1,"say":"dismiss"}`:                           {V: 1, Say: SayDismiss},
		`{"v":1,"say":"work"}`:                              {V: 1, Say: SayWork},
		`{"v":1,"say":"stop"}`:                              {V: 1, Say: SayStop},
		`{"v":1,"say":"no","why":"it"}`:                     {V: 1, Say: SayNo, Why: "it"},
		`{"v":2,"say":"key","key":"k"}`:                     {V: 2, Say: SayKey, Key: "k"},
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

// keyedBuild starts a build that tells which key it has and returns its "ready".
func keyedBuild(t *testing.T, mode string, s Start) (Message, *Child) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(childVar, mode)
	s.Program = self
	if s.Stdout == nil {
		s.Stdout, s.Stderr = io.Discard, io.Discard
	}
	c, err := Run(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Kill)
	m, err := c.Ready(context.Background(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return m, c
}

func TestTheBuildGetsTheKeyOfItsParent(t *testing.T) {
	const key = "sesame-of-the-page"
	log := filepath.Join(t.TempDir(), "start.log")
	var out bytes.Buffer
	m, c := keyedBuild(t, "keyed", Start{Key: key, Log: log, Stdout: &out, Stderr: &out})
	if m.Why != key || m.Unfit != "" || m.V != 4 {
		t.Error(m.Why == key, m.Unfit, m.V)
	}
	c.Stop(time.Minute)
	written, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(written), "a build started") {
		t.Fatal(err, string(written))
	}
	if strings.Contains(string(written)+out.String(), key) {
		t.Error("the key is in what the build wrote")
	}
}

// A trial has no key: the line is there, so that it does not wait.
func TestABuildWithoutAKeyDoesNotWaitForOne(t *testing.T) {
	if m, _ := keyedBuild(t, "keyed", Start{}); m.Why != "" {
		t.Error("a key from nowhere")
	}
}

func TestWhatABuildStartsHasNeitherPipe(t *testing.T) {
	if m, _ := keyedBuild(t, "inherits", Start{Key: "k"}); m.Unfit != "" {
		t.Error("open in it:", m.Unfit)
	}
}

// A build of version 1 under this parent passes over the key and says its version.
func TestAnOlderBuildStartsUnderThisParent(t *testing.T) {
	if m, _ := keyedBuild(t, "old", Start{Key: "k"}); m.V != 1 {
		t.Error(m.V)
	}
}

// A parent of version 1, or one whose version cannot be read, writes no key: the build does not wait
// for it.
func TestThisBuildDoesNotWaitForAnOlderParent(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for version, known := range map[string]int64{"1": 1, "nonsense": 0} {
		t.Run(version, func(t *testing.T) {
			downR, downW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			upR, upW, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(self)
			cmd.Env = append(os.Environ(), childVar+"=keyed", ParentVar+"="+version)
			cmd.ExtraFiles = []*os.File{downR, upW}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			_, _ = downR.Close(), upW.Close()
			defer func() {
				_ = downW.Close()
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				_ = upR.Close()
			}()
			select {
			case m := <-receive(upR):
				// The build knows how old its parent is, for what it says of going back.
				if m.Say != SayReady || m.Why != "" || m.Event != known || known >= BackContract {
					t.Error(m.Say, m.Why != "", m.Event)
				}
			case <-time.After(time.Minute):
				t.Fatal("it waits for a key")
			}
		})
	}
}
