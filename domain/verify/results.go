package verify

// How each check ended, and what its commands took, is kept beside the lines: the checks that do not finish
// leave no document behind, and their time is written nowhere else. A line has the time of the commands run
// since the line before it in its profile, and where nobody knows how a time divides it has none.

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// The time of a check is the wall time of its commands, as Reel's own runner saw them. Another way to take or
// divide it is another version: the records are never changed, so old and new ones are told apart by it alone.
const (
	timeSource = "checks"
	timeMethod = "1"
)

// CheckResults are how each check ended, one for each of Lines and in their order.
func (r Report) CheckResults() (out []journal.CheckEnd) {
	for _, p := range r.results {
		for _, l := range p.lines {
			out = append(out, journal.CheckEnd{Profile: p.profile, Check: l.check, State: l.state, Reason: l.note,
				Seconds: l.seconds, Source: timeSource, Availability: cmp.Or(l.how, journal.NotApplicable), MethodVersion: timeMethod})
		}
	}
	return out
}

// meter adds up what the commands took since the last line. A nil one counts nothing.
type meter struct {
	now   func() time.Time
	spent time.Duration
	ran   bool
}

func newMeter(now func() time.Time) *meter {
	if now == nil {
		now = time.Now
	}
	return &meter{now: now}
}

// fresh forgets what no line took, so that it is not the next profile's.
func (m *meter) fresh() *meter {
	if m != nil {
		m.spent, m.ran = 0, false
	}
	return m
}

// took is the time of a line, both empty where no command ran for it.
type took struct {
	seconds *float64
	how     journal.Availability
}

func (m *meter) take() (t took) {
	if m == nil || !m.ran {
		return t
	}
	seconds := m.spent.Seconds()
	m.fresh()
	return took{&seconds, journal.Measured}
}

// timed adds up the wall time of the commands of the checks. A question to a tool is no command of a check,
// and one that was never started took no time.
type timed struct {
	Runner
	meter *meter
}

func (t timed) Run(ctx context.Context, c Command) (Done, error) {
	if c.Question {
		return t.Runner.Run(ctx, c)
	}
	start := t.meter.now()
	done, err := t.Runner.Run(ctx, c)
	if !done.Unstarted && done.Uncopied == "" {
		t.meter.spent += t.meter.now().Sub(start)
		t.meter.ran = true
	}
	return done, err
}

// share says of the lines from the given one, which are of the same commands, that nobody knows how the time
// divides among them.
func (r *result) share(from int) {
	lines := r.lines[from:]
	if len(lines) < 2 || !slices.ContainsFunc(lines, func(l line) bool { return l.how == journal.Measured }) {
		return
	}
	for i := range lines {
		lines[i].took = took{how: journal.Unavailable}
	}
}
