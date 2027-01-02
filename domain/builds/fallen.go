package builds

import (
	"errors"
	"time"
)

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

// FallBack is the build to go back to by itself from the current one, a build of main. Where that build changed the records, ReturnsByItself
// says besides whether the copy of them may be put back.
func FallBack(s State, current Build, list []Build) (string, bool) {
	previous, ok := find(list, s.Previous)
	if s.Trying != nil || current.Main == nil || current.Release != nil || !ok || previous.Unfit != "" {
		return "", false
	}
	return previous.Commit, true
}

// ReturnsByItself says why Reel may not put the copy of the records back by itself, with nobody asked; nil also where there is no copy.
// last is as of MayReturn, and settled the fingerprint of the records now, which must be the one they had before the build that made the
// copy did any work: what has no event, such as a connection or the claim of a message, would be lost or done twice.
func (s State) ReturnsByItself(last int64, settled string) error {
	if s.Back.Copy == "" {
		return nil
	}
	if err := s.MayReturn(last); err != nil {
		return err
	}
	switch {
	case s.Back.Settled == "":
		return errors.New("It is not known whether something was done since this build changed how the records are kept.")
	case s.Back.Settled != settled:
		return errors.New("Settings or Reel's notes changed since this build changed how the records are kept, and going back would lose that.")
	}
	return nil
}
