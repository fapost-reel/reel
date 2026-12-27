package external_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

var began = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

var stages = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}

// event happened at the hour and was recorded a day later, as one Reel learned of late.
func event(seq int64, kind, stage string, hour int) journal.Event {
	at := began.Add(time.Duration(hour) * time.Hour)
	return journal.Event{Seq: seq, Type: kind, Reason: stage, OccurredAt: at, RecordedAt: at.Add(24 * time.Hour)}
}

func TestAStageWaitsUntilItsEnd(t *testing.T) {
	now := began.Add(10 * time.Hour)
	for name, tt := range map[string]struct {
		events []journal.Event
		open   [2]bool
		seq    [2]int64
		lasted [2]time.Duration
	}{
		"nothing began": {},
		"the first waits": {
			events: []journal.Event{event(5, external.Waiting, "team-review", 0)},
			open:   [2]bool{true, false}, seq: [2]int64{5, 0}, lasted: [2]time.Duration{10 * time.Hour, 0},
		},
		"the first ended and the second waits": {
			events: []journal.Event{event(5, external.Waiting, "team-review", 0), event(8, external.Ended, "team-review", 3), event(9, external.Waiting, "qa", 3)},
			open:   [2]bool{false, true}, seq: [2]int64{5, 9}, lasted: [2]time.Duration{3 * time.Hour, 7 * time.Hour},
		},
		"both ended": {
			events: []journal.Event{event(5, external.Waiting, "team-review", 0), event(8, external.Ended, "team-review", 3), event(9, external.Waiting, "qa", 3), event(12, external.Ended, "qa", 4)},
			seq:    [2]int64{5, 9}, lasted: [2]time.Duration{3 * time.Hour, time.Hour},
		},
		"a second end and the end of one that never began change nothing": {
			events: []journal.Event{event(5, external.Waiting, "team-review", 0), event(8, external.Ended, "team-review", 3), event(9, external.Ended, "team-review", 6), event(10, external.Ended, "qa", 6)},
			seq:    [2]int64{5, 0}, lasted: [2]time.Duration{3 * time.Hour, 0},
		},
		"a stage the route has not and another event are passed over": {
			events: []journal.Event{event(5, external.Waiting, "legal", 0), event(6, "run.completed", "team-review", 0)},
		},
		"a clock that was set back gives no time and not a negative one": {
			events: []journal.Event{event(5, external.Waiting, "team-review", 3), event(8, external.Ended, "team-review", 1)},
			seq:    [2]int64{5, 0},
		},
	} {
		t.Run(name, func(t *testing.T) {
			waits := external.Waits(stages, tt.events)
			if len(waits) != len(stages) {
				t.Fatalf("%d waits for %d stages", len(waits), len(stages))
			}
			for i, w := range waits {
				if w.Stage != stages[i] || w.Open() != tt.open[i] || w.Seq != tt.seq[i] || w.Lasted(now) != tt.lasted[i] {
					t.Errorf("%s: open %v, number %d, lasted %s; want %v, %d, %s", w.Name, w.Open(), w.Seq, w.Lasted(now), tt.open[i], tt.seq[i], tt.lasted[i])
				}
			}
		})
	}
	if external.Waits(nil, []journal.Event{event(5, external.Waiting, "team-review", 0)}) != nil {
		t.Error("a route without external stages waits for something")
	}
}

func TestOnlyASignalReelHasIsKnown(t *testing.T) {
	for signal, want := range map[external.Signal]bool{external.Person: true, external.Approved: true, "": false, "forge": false, "Person": false} {
		if signal.Known() != want {
			t.Errorf("%q: known %v", signal, !want)
		}
	}
}
