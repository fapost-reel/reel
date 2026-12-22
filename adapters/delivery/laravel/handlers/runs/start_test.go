package runs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/process"
)

// A start takes seconds, and a button pressed twice, or in two windows, starts one run.
func TestRunPressedTwice(t *testing.T) {
	e := reeltest.New(t)
	task(e, "small-change", process.T1)
	m := &machine{e: e, takes: 300 * time.Millisecond}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID

	first := press(e, url, at, at+"/runs", `{"task":"small-change"}`)
	second := press(e, url, at, at+"/runs", `{"task":"small-change"}`)
	answers := make(chan string, 2)
	for _, p := range []func() (int, string, error){first, second} {
		go func() {
			status, text, err := p()
			if err != nil || status != 200 {
				text = "failed: " + text
			}
			answers <- text
		}()
	}
	said := <-answers + <-answers
	got := allRuns(e)
	if len(got) != 1 || strings.Contains(said, "failed: ") {
		t.Fatalf("%d runs, %q", len(got), said)
	}
	// The second is told why in words of Reel, not of the database.
	if !strings.Contains(said, "has a run that is not finished") || strings.Contains(said, "constraint") {
		t.Errorf("the answers say %q", said)
	}
}
