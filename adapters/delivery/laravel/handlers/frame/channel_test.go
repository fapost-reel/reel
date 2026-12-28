package frame_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A run that is over stays among those not finished while the person has to say yes to a message about it.
func TestARunWithAMessageToTheTeamIsNotFinished(t *testing.T) {
	t.Parallel()
	e := newRecords(t)
	merged := func(task, state string) nodes.Run {
		r := e.run(task, nodes.RunCompleted)
		pull := "https://example.invalid/pull/" + task
		e.event(r, nodes.PullOpened, pull)
		e.event(r, nodes.PullMerged, "")
		reason := func(record external.MessageRecord) string {
			record.Pull, record.Moment, record.Name = pull, external.MomentMerged, "backend"
			s, err := record.Reason()
			e.Must(err)
			return s
		}
		e.event(r, external.MessageAsks, reason(external.MessageRecord{Text: "It is in", Place: &external.ChannelPlace{Channel: "C1", Name: "backend"}}))
		var seq int64
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) { seq, err = tx.LastEvent(); return err }))
		if state != "" {
			e.event(r, state, reason(external.MessageRecord{Asks: seq}))
		}
		return r
	}
	asks, sent, skipped, unknown := merged("asks", ""), merged("sent", external.MessageSent), merged("skipped", external.MessageSkipped), merged("unknown", external.MessageUnknown)
	// A newer run that was called off does not hide what the older one waits for.
	e.run("asks", nodes.RunRunning)

	var list []struct {
		ID                    string
		Finished, MessageAsks bool
	}
	e.Get("/projects/"+e.Project.ID+"/runs/"+e.like.ID).Prop(t, "runs", &list)
	for r, open := range map[string]bool{asks.ID: true, sent.ID: false, skipped.ID: false, unknown.ID: true} {
		at := slices.IndexFunc(list, func(one struct {
			ID                    string
			Finished, MessageAsks bool
		}) bool {
			return one.ID == r
		})
		if at < 0 || list[at].Finished == open || list[at].MessageAsks != open {
			t.Errorf("%s of %+v", r, list)
		}
	}
	overview := e.Get("/").HTML
	for r, open := range map[string]bool{asks.ID: true, unknown.ID: true, sent.ID: false} {
		if strings.Contains(overview, r) != open {
			t.Errorf("the page of all projects shows %s: %v", r, !open)
		}
	}
}
