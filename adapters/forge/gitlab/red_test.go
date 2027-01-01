package gitlab

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
)

// The jobs that broke a pipeline are named, one that may fail and a skipped one are not, and the time
// is that of the pipelines that are over.
func TestRedPipelinesNameTheirJobs(t *testing.T) {
	t.Parallel()
	minute := func(n int) string { return time.Date(2026, 12, 1, 0, n, 0, 0, time.UTC).Format(time.RFC3339) }
	timed := func(from, to int) func(*gitlabtest.Pipeline) {
		return func(p *gitlabtest.Pipeline) { p.Created, p.Updated = minute(from), minute(to) }
	}
	f, s := ready(t)
	pipe(s, head, "failed", timed(2, 5), jobs(gitlabtest.Job{Name: "test", Status: "failed"}, gitlabtest.Job{Name: "lint", Status: "canceled"},
		gitlabtest.Job{Name: "flaky", Status: "failed", AllowFailure: true}, gitlabtest.Job{Name: "deploy", Status: "skipped"}))
	pipe(s, head, "success", timed(3, 9))
	pipe(s, head, "running", timed(1, 40))
	pipe(s, head, "canceling", timed(1, 50), jobs(gitlabtest.Job{Name: "slow", Status: "canceled"}))
	got, err := f.State(ctx, repo, "ada", 1, nil)
	if err != nil || got.Failed != 2 || got.Unnamed != 0 || !slices.Equal(got.Red, []string{"lint", "slow", "test"}) ||
		got.Took.Done.Sub(got.Took.Began) != 7*time.Minute {
		t.Errorf("%+v: %v", got, err)
	}
}

// Which job it was is a word beside the verdict: where the jobs cannot be had, the checks are red all
// the same, and those of another pipeline are named.
func TestARedPipelineStaysRedWithoutItsJobs(t *testing.T) {
	t.Parallel()
	f, s, _ := client(t)
	s.Add("work", "main", "opened", head, gitlabtest.ProjectID)
	pipe(s, head, "failed", jobs(gitlabtest.Job{Name: "test", Status: "failed"}))
	pipe(s, head, "failed", jobs(gitlabtest.Job{Name: "lint", Status: "failed"}))
	var asked atomic.Int32
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/jobs") && asked.Add(1) != 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(broken.Close)
	f.BaseURL = broken.URL
	got, err := f.State(ctx, repo, "ada", 1, nil)
	if err != nil || got.Failed != 2 || len(got.Red) != 1 || got.Unnamed != 1 {
		t.Errorf("%+v: %v", got, err)
	}
}
