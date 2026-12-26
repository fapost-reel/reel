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
	// Agent is an agent a person talks to, acting through Reel's tools.
	Agent Actor = "agent"
)

// Who is the one an action comes from, when it is not the person at the page: the actor, and for an
// agent the conversation it acted in and the program that holds it.
type Who struct {
	Actor                Actor
	Conversation, Client string
}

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
	// Conversation and Client say where an agent acted; empty for every other actor.
	Conversation, Client string
	// Version is which Reel wrote the event.
	Version                string
	OccurredAt, RecordedAt time.Time
}
