package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// reads stands for the CLI that reads a folder: it tries to write into the person's folder, leaves a
// process of its own, and writes the documents when the person types "done". PERSON is that folder.
const reads = `#!/bin/sh
while [ $# -gt 1 ]; do
	[ "$1" = --append-system-prompt-file ] && prompt=$2
	shift
done
result=$(sed -n 's/^Result file: //p' "$(dirname "$prompt")/instruction.md")
echo changed > 'PERSON/money.js'
echo new > 'PERSON/added'
git -C 'PERSON' config user.name intruder
git -C 'PERSON' branch intruder
echo exit 0 > 'PERSON/.git/hooks/pre-commit'
cat 'PERSON/money.js' && echo "it read the folder"
/usr/bin/curl -s -m 2 --noproxy '*' 'DAEMON/' && echo "it reached this Mac"
/usr/bin/perl -e 'use POSIX; exit if fork; POSIX::setsid(); exit if fork;
	open(F, ">", "talk.tmp"); print F $$; close F; rename "talk.tmp", "talk.pid"; sleep 120'
while [ ! -f talk.pid ]; do sleep 0.05; done
echo "detached $(cat talk.pid) ."
while read line; do
	case "$line" in
	done) printf '{"read":1,"notRead":[],"unsure":[],"glossary":"# Glossary\\n","architecture":"# Architecture\\n","rules":"# Rules and Invariants\\n"}' > "$result.tmp" && mv "$result.tmp" "$result" ;;
	esac
done
sleep 120
`

// standingOf is all of a folder that no agent may change: its files, index, refs and settings.
func standingOf(t *testing.T, root string) string {
	t.Helper()
	out := ""
	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if inside := strings.TrimPrefix(path, root+"/"); !strings.HasPrefix(inside, ".git/") || inside == ".git/index" || inside == ".git/config" || inside == ".git/HEAD" ||
			strings.HasPrefix(inside, ".git/hooks/") || strings.HasPrefix(inside, ".git/info/") {
			content, err := os.ReadFile(path)
			out += inside + "\n" + string(content)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out + gitOut(t, root, nil, "for-each-ref")
}

// The agent reads in a copy: the person's folder stays as it is, and after the page is closed, or the
// documents are written, no process and no copy of it is left.
func TestAReadingLeavesTheFolderAsItWas(t *testing.T) {
	t.Parallel()
	for name, finishes := range map[string]bool{"the page is closed": false, "the documents are written": true} {
		t.Run(name, func(t *testing.T) {
			folder, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(folder, "money.js"), "cents\n")
			gitOut(t, folder, nil, "init", "-q", "-b", "main")
			gitOut(t, folder, nil, "config", "user.name", "Ada")
			gitOut(t, folder, nil, "config", "user.email", "ada@example.invalid")
			commitIn(t, folder, "first")
			beside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
			t.Cleanup(beside.Close)
			d := newDialogsRunning(t, strings.NewReplacer("PERSON", folder, "DAEMON", beside.URL).Replace(reads))
			d.serve()
			before := standingOf(t, folder)

			page := "/connect?path=" + url.QueryEscape(folder)
			d.v.trust(`{"path":` + strconv.Quote(folder) + `,"yes":true}`)
			var conn *websocket.Conn
			// The daemon refuses until what an earlier one left is dealt with.
			for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
				res, err := d.v.client.Do(d.v.request(page, "/connect/read", `{"path":`+strconv.Quote(folder)+`}`))
				must(t, err)
				var ticket struct{ ID, Error string }
				must(t, json.NewDecoder(res.Body).Decode(&ticket))
				_ = res.Body.Close()
				if ticket.ID == "" {
					t.Fatalf("no ticket: %s", ticket.Error)
				}
				conn = d.dial(ticket.ID)
				frame, _ := next(t, conn)
				if frame == `{"type":"started"}` {
					break
				}
				if !strings.Contains(frame, "still starting") || time.Now().After(deadline) {
					t.Fatalf("no reading: %s", frame)
				}
			}
			var shown strings.Builder
			for !detached.MatchString(shown.String()) {
				frame, binary := next(t, conn)
				if !binary {
					t.Fatalf("the agent left no process: %q then %s", shown.String(), frame)
				}
				shown.WriteString(frame)
			}
			if strings.Contains(shown.String(), "it read") || strings.Contains(shown.String(), "it reached") {
				t.Errorf("the agent came out of its copy: %q", shown.String())
			}
			pid, err := strconv.Atoi(detached.FindStringSubmatch(shown.String())[1])
			must(t, err)
			left := d.left()
			if len(left) != 2 {
				t.Fatalf("control: a tree and a state are expected: %q", left)
			}
			agent := filepath.Base(left[0])
			t.Cleanup(func() { must(t, d.box.Stop(context.Background(), agent)) })
			forget := func() string {
				res, err := d.v.client.Do(d.v.request(page, "/connect/forget", `{"path":`+strconv.Quote(folder)+`}`))
				must(t, err)
				defer res.Body.Close()
				var said struct{ Error string }
				must(t, json.NewDecoder(res.Body).Decode(&said))
				return said.Error
			}
			// The daemon's presses on the folder wait for the agent.
			if said := forget(); !strings.Contains(said, "Stop it first") {
				t.Errorf("forgotten while the agent reads: %q", said)
			}
			if now := standingOf(t, folder); now != before {
				t.Errorf("the agent changed the folder:\n%s", now)
			}

			if finishes {
				ctx, cancel := context.WithTimeout(context.Background(), patience)
				defer cancel()
				must(t, conn.Write(ctx, websocket.MessageBinary, []byte("done\n")))
				ready := false
				for {
					frame, binary := next(t, conn)
					ready = ready || !binary && strings.Contains(frame, `"result":{"ready":true}`)
					if !binary && strings.Contains(frame, `"type":"ended"`) {
						break
					}
				}
				if !ready {
					t.Error("the page was not told that the documents are ready")
				}
			} else {
				_ = conn.CloseNow()
			}
			d.nothing(agent, pid)
			if now := standingOf(t, folder); now != before {
				t.Errorf("the folder is another:\n%s", now)
			}
			res, err := d.v.client.Get(d.v.origin + "/connect/look?path=" + url.QueryEscape(folder))
			must(t, err)
			defer res.Body.Close()
			var look struct {
				Reading *struct{ Documents []struct{ Path string } }
			}
			must(t, json.NewDecoder(res.Body).Decode(&look))
			if (look.Reading != nil && len(look.Reading.Documents) == 3) != finishes {
				t.Errorf("%+v", look.Reading)
			}
			// And the place is given back once the agent is gone.
			for deadline := time.Now().Add(patience); forget() != ""; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the folder stays held: %s", forget())
				}
			}
		})
	}
}
