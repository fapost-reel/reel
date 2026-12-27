package sqlite

import (
	"testing"
	"time"
)

// What does not answer is counted in the records: opened again, they know since when.
func TestASilenceIsKnownOverARestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	silent := func(what string) bool {
		t.Helper()
		f.engine.Now = func() time.Time { return now }
		long, err := f.engine.Silent(f.ctx, what, 24*time.Hour)
		f.must(err)
		return long
	}
	again := func() {
		t.Helper()
		f.must(f.store.Close())
		f.store, f.engine = engineOn(t, f.dir)
	}
	if silent("a") {
		t.Error("long at the first look")
	}
	now = now.Add(12 * time.Hour)
	silent("a")
	again()
	now = now.Add(11 * time.Hour)
	if silent("a") {
		t.Error("long within the day")
	}
	now = now.Add(time.Hour)
	if !silent("a") || silent("b") {
		t.Error("after a day one of them alone is silent for long")
	}
	f.must(f.engine.Heard(f.ctx, "a"))
	f.must(f.engine.Heard(f.ctx, "a"))
	again()
	if silent("a") {
		t.Error("it answered, and the count goes on")
	}
}
