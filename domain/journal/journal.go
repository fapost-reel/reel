// Package journal holds the records Reel only ever appends: events, which say what happened, and
// observations, which say what was measured.
package journal

import "time"

// Actor is who did something.
type Actor string

const (
	Person    Actor = "person"
	Reel      Actor = "reel"
	Autopilot Actor = "autopilot"
	Executor  Actor = "executor"
	// ExternalEdit marks what somebody changed in a file without Reel.
	ExternalEdit Actor = "external_edit"
)

// Scope says what a record is about. A field is empty when the record is above that level.
type Scope struct{ Project, Task, Run, Node, Attempt string }

// Event is one thing that happened. Seq is given by the store, grows by one and is the cursor a
// reader follows. OccurredAt and RecordedAt differ when a runtime reports late.
type Event struct {
	Seq int64
	Scope
	Type   string
	Actor  Actor
	Reason string
	// Version is which Reel wrote the event.
	Version                string
	OccurredAt, RecordedAt time.Time
}
