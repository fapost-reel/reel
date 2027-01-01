package runs_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

type held struct {
	Tasks []struct {
		Task string `json:"task"`
		Why  string `json:"why"`
		Run  string `json:"run"`
	} `json:"tasks"`
}

// The page is told what a press would say, with the run that holds the task. An account to choose
// holds nothing: the press itself asks for it.
func TestWhatHoldsTheStartsIsAnswered(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	m := &machine{e: e, holds: map[string]lead.TaskStart{
		"a": {Err: fmt.Errorf("%w: the manual run of z works in the checkout: finish or cancel it, then run again", nodes.ErrCheckoutTaken), Run: "r1"},
		"b": {Err: &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Err: errors.New("choose an account")}},
	}}
	d := e.Deps()
	d.Machine = m
	url := e.Serve(d)
	at := url + "/projects/" + e.Project.ID + "/starts"

	var got held
	getJSON(e, at+"?task=a&task=b&task=c&task=a", &got)
	if len(got.Tasks) != 3 || !slices.Equal(m.looked[0], []string{"a", "b", "c"}) {
		t.Fatalf("%+v, looked %q", got.Tasks, m.looked)
	}
	a, b, c := got.Tasks[0], got.Tasks[1], got.Tasks[2]
	if a.Task != "a" || a.Run != "r1" || a.Why != "The manual run of z works in the checkout: finish or cancel it, then run again." {
		t.Errorf("a held task: %+v", a)
	}
	if b.Why != "" || b.Run != "" || c.Why != "" || c.Task != "c" {
		t.Errorf("tasks nothing holds: %+v %+v", b, c)
	}

	// With no task asked of nothing is looked at.
	var none held
	getJSON(e, at, &none)
	if none.Tasks == nil || len(none.Tasks) != 0 || len(m.looked) != 1 {
		t.Errorf("%+v, looked %q", none.Tasks, m.looked)
	}
	// A look that failed is no reason on a task, and neither is one of no project.
	m.noLook = errors.New("the database is locked")
	for address, status := range map[string]int{at + "?task=a": 500, url + "/projects/nobody/starts?task=a": 404} {
		res, err := e.Client().Get(address)
		e.Must(err)
		_ = res.Body.Close()
		if res.StatusCode != status {
			t.Errorf("%s answers %d", address, res.StatusCode)
		}
	}
}

func TestAReelThatStartsNothingSaysSoOfEachTask(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	url := e.Serve(e.Deps())
	var got held
	getJSON(e, url+"/projects/"+e.Project.ID+"/starts?task=a", &got)
	if len(got.Tasks) != 1 || got.Tasks[0].Why != "This Reel starts no runs." {
		t.Errorf("%+v", got.Tasks)
	}
}
