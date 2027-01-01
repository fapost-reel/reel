package main

// A next under a follower ("make follow"), with real processes: it stops when it is asked and
// nothing is under way, keeps the token it was handed, and ends with its follower.

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/domain/nodes"
)

// busyVar is a file: while it is there, a dialog is open in the played program.
const busyVar = "REEL_TEST_BUSY"

// openDialog keeps a dialog open in the daemon of e while the file is there.
func openDialog(file string) {
	wired = func(e *nodes.Engine) {
		if _, err := os.Stat(file); err != nil {
			return
		}
		leave, err := e.Enter(context.Background(), nodes.Work{Kind: nodes.WorkDialog, Undo: true})
		if err != nil {
			panic(err)
		}
		go func() {
			for _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist); _, err = os.Stat(file) {
				time.Sleep(10 * time.Millisecond)
			}
			leave()
		}()
	}
}

// followedNext starts next under a follower and returns once it serves, with its port.
func followedNext(t *testing.T, p pair, token, port string) (*local.Followed, string) {
	t.Helper()
	self, err := os.Executable()
	must(t, err)
	out := &output{}
	f, err := local.RunFollowed(local.StartFollowed{Program: self, Token: token, Stdout: out, Stderr: out,
		Args: []string{"serve", "--next", "--data", p.next, "--beside", p.stable, "--port", port, "--assets", page(t), "--no-open"}})
	must(t, err)
	t.Cleanup(f.Kill)
	var origin string
	eventually(t, "serving", func() bool {
		select {
		case <-f.Done:
			t.Fatal(f.Why(), out.String())
		default:
		}
		_, after, ok := strings.Cut(out.String(), "Reel serves ")
		origin, _, _ = strings.Cut(after, "\n")
		return ok && strings.Contains(after, "\n")
	})
	u, err := url.Parse(origin)
	must(t, err)
	return f, u.Port()
}

func ends(t *testing.T, f *local.Followed) {
	t.Helper()
	select {
	case <-f.Done:
	case <-time.After(patience):
		t.Fatal("it goes on")
	}
	if strings.HasPrefix(f.Why(), "it ended with") {
		t.Error(f.Why())
	}
}

// Asked while a dialog is open it names it and goes on; once it is closed it ends. The next of the
// next build, handed the same token, lets in the browser that was in.
func TestAFollowedNextStopsOnlyWhenIdle(t *testing.T) {
	p := newPair(t)
	busy := t.TempDir() + "/busy"
	must(t, os.WriteFile(busy, nil, 0o600))
	t.Setenv(playVar, "parent")
	t.Setenv(busyVar, busy)
	f, port := followedNext(t, p, "the-followers-token", "0")
	v := visit(t, p.next)
	ctx := context.Background()
	for range 2 {
		if underWay, err := daemon.Connect(p.next).StopIfIdle(ctx); err != nil || !slices.Equal(underWay, []string{"dialog"}) {
			t.Fatal(underWay, err)
		}
	}
	select {
	case <-f.Done:
		t.Fatal("it stopped with a dialog open:", f.Why())
	case <-time.After(100 * time.Millisecond):
	}
	must(t, os.Remove(busy))
	eventually(t, "it stops", func() bool {
		underWay, err := daemon.Connect(p.next).StopIfIdle(ctx)
		must(t, err)
		return len(underWay) == 0
	})
	ends(t, f)

	again, _ := followedNext(t, p, "the-followers-token", port)
	res, err := v.client.Get(v.origin + "/")
	must(t, err)
	_, _ = io.Copy(io.Discard, res.Body)
	must(t, res.Body.Close())
	if res.StatusCode != http.StatusOK {
		t.Error("the browser that was in is answered", res.Status)
	}
	again.Stop(patience)
	ends(t, again)
}

// The command is a followed next's alone, and only next runs under a follower.
func TestOnlyAFollowedNextAnswersStop(t *testing.T) {
	p := newPair(t)
	p.startStable()
	p.startNext()
	for _, data := range []string{p.stable, p.next} {
		if _, err := daemon.Connect(data).StopIfIdle(context.Background()); !errors.Is(err, daemon.ErrNoStop) {
			t.Error(data, err)
		}
	}
	self, err := os.Executable()
	must(t, err)
	t.Setenv(playVar, "parent")
	q := newPair(t)
	out := &output{}
	f, err := local.RunFollowed(local.StartFollowed{Program: self, Token: "token", Stdout: out, Stderr: out,
		Args: []string{"serve", "--data", q.stable, "--beside", q.next, "--port", "0", "--assets", page(t), "--no-open"}})
	must(t, err)
	t.Cleanup(f.Kill)
	select {
	case <-f.Done:
	case <-time.After(patience):
		t.Fatal("stable runs under a follower:", out.String())
	}
	if !strings.Contains(out.String(), "--next") {
		t.Error(out.String())
	}
}

// A follower that was killed leaves no next behind, also when what next writes went to the follower:
// writing into a pipe nobody reads does not kill it half done.
func TestAFollowedNextEndsWithItsFollower(t *testing.T) {
	p := newPair(t)
	self, err := os.Executable()
	must(t, err)
	tokenRead, token, err := os.Pipe()
	must(t, err)
	outRead, out, err := os.Pipe()
	must(t, err)
	// Nobody reads what it writes, from the first line on.
	must(t, outRead.Close())
	cmd := exec.Command(self, "serve", "--next", "--data", p.next, "--beside", p.stable, "--port", "0", "--assets", page(t), "--no-open")
	cmd.Env = append(os.Environ(), playVar+"=parent", local.FollowVar+"=1")
	cmd.ExtraFiles = []*os.File{tokenRead}
	cmd.Stdout, cmd.Stderr = out, out
	_, err = token.WriteString("token\n")
	must(t, err)
	must(t, cmd.Start())
	must(t, tokenRead.Close())
	must(t, out.Close())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	eventually(t, "serving", func() bool {
		select {
		case err := <-done:
			t.Fatal("it ended:", err)
		default:
		}
		about, err := daemon.Connect(p.next).About(context.Background())
		return err == nil && about.Line == daemon.Next
	})
	// It has written its line by now, or does so before it ends.
	time.Sleep(200 * time.Millisecond)
	must(t, token.Close())
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(patience):
		t.Fatal("it goes on")
	}
}
