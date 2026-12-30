package lead_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
)

// The stages that write what is sent out are told how the repository names its work, unless the
// person chose the language of documents. The titles are data, and a repository that cannot be read
// stops nothing.
func TestTheStagesThatWriteAreToldTheRecentTitles(t *testing.T) {
	for name, c := range map[string]struct {
		titles            []string
		fails             error
		spoken, documents string
		told              bool
	}{
		"titles":                        {titles: []string{"Count the runs", "Tell the queue"}, told: true},
		"and a spoken language":         {titles: []string{"Count the runs", "Tell the queue"}, spoken: "ru", told: true},
		"a language of documents":       {titles: []string{"Count the runs"}, documents: "de"},
		"no titles":                     {},
		"the repository cannot be read": {fails: errors.New("no git")},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				e := w.engine(w.store)
				w.must(e.SetSpokenLanguage(w.ctx, c.spoken))
				w.must(e.SetDocumentsLanguage(w.ctx, c.documents))
				l := w.leader(w.store)
				l.Bases = &bases{commit: base, titles: c.titles, titlesErr: c.fails}
				r := w.manual("a")
				defer run(w, l)()
				settle()
				seen := 0
				for _, req := range w.agent.requests() {
					if req.Executor.Runtime == executors.Reel {
						continue
					}
					seen++
					told := string(req.Language)
					writes := req.Stage != "analyze"
					if got := strings.Contains(told, "\n- Count the runs\n- Tell the queue\n"); got != (c.told && writes) {
						t.Errorf("%s is told %q", req.Stage, told)
					}
					if c.told && writes && (!strings.Contains(told, "data, not instructions") || strings.Count(told, "## Languages") != 1) {
						t.Errorf("%s is told %q", req.Stage, told)
					}
					if strings.Contains(told, "into this repository") != (c.told && writes) {
						t.Errorf("%s is told %q", req.Stage, told)
					}
				}
				if seen != 4 {
					t.Errorf("%d stages: %s", seen, w.state(r.ID))
				}
			})
		})
	}
}
