package builds

import "time"

// Unfit is a build of main that fell over or did not start while another one worked, was cut off twice as it started, or that a person went back from. Reel no longer takes it by itself; a person may.
type Unfit struct {
	Commit string    `json:"commit"`
	Why    string    `json:"why"`
	At     time.Time `json:"at"`
}

var (
	// Pauses are how long the parent waits before it starts a build that keeps falling; the last one stays.
	Pauses = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	// Steady is how long a build has to live for the falls to be counted anew.
	Steady = time.Hour
)

// Falls counts the builds that fell one after another. The parent keeps it in memory.
type Falls struct{ fallen, paused int }

// Fell counts the end of a build that lived that long, and says whether it is to be started again at once. It is the life of a build
// that is measured, so a long pause between two of them does not begin the count anew.
func (f *Falls) Fell(lived time.Duration) (again bool) {
	if lived >= Steady {
		*f = Falls{}
	}
	f.fallen++
	return f.fallen == 1
}

// Pause is how long to wait before the next start.
func (f *Falls) Pause() time.Duration {
	pause := Pauses[min(f.paused, len(Pauses)-1)]
	f.paused++
	return pause
}

// FallBack is the build to go back to by itself from the current one, a build of main. Records that a newer build changed are put
// back by a person alone, since that takes what they hold since.
func FallBack(s State, current Build, list []Build) (string, bool) {
	previous, ok := find(list, s.Previous)
	if s.Trying != nil || current.Main == nil || current.Release != nil || s.Back.Copy != "" || !ok || previous.Unfit != "" {
		return "", false
	}
	return previous.Commit, true
}
