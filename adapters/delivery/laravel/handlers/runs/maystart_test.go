package runs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/process"
)

// The list does not offer what the start would refuse by Jig's files.
func TestTheListSaysWhatJigsFilesRefuse(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Machine = &machine{e: e}
	url := e.Serve(d)
	task(e, "done", process.T1)
	task(e, "open", process.T1)
	task(e, "other-class", process.T3)
	for _, id := range []string{"done", "other-class"} {
		state := filepath.Join(e.Project.Path, ".ai", "workspace", "tasks", id, "state")
		b, err := os.ReadFile(state)
		e.Must(err)
		e.Must(os.WriteFile(state, []byte(strings.Replace(string(b), "status: active", "status: consolidated", 1)), 0o644))
	}

	var got listed
	getJSON(e, url+"/projects/"+e.Project.ID+"/tasks", &got)
	if len(got.Tasks) != 3 {
		t.Fatalf("%+v", got.Tasks)
	}
	why := got.Tasks[0].Why
	if !strings.Contains(why, `is "consolidated"`) || !strings.HasSuffix(why, ".") || strings.Contains(why, "refused:") {
		t.Errorf("a closed task: %q", why)
	}
	if got.Tasks[1].Why != "" {
		t.Errorf("an open task: %q", got.Tasks[1].Why)
	}
	// What already stands in the way is not written over.
	if !strings.Contains(got.Tasks[2].Why, "No route for class T3") {
		t.Errorf("a closed task with no route: %q", got.Tasks[2].Why)
	}
}
