---
id: convention-core-ports
type: convention
status: active
domains: []
paths:
  - domain/nodes/ports.go
  - "domain/executors/**"
  - "adapters/store/**"
  - "adapters/tasks/**"
  - "adapters/runtime/**"
  - "adapters/project/**"
summary: What implementations of Store, Content, Source, Runtime and Tasks may, must and must not do.
reviewed_at: 2026-12-22
---
# What the core's ports promise

## Practice

An implementation of a port keeps these promises, and its tests show it.

**Store** (`domain/nodes`)

- MAY keep records as it likes and serve readers in parallel.
- MUST write a transaction as a whole or not at all, give a read one consistent view, return events in order
  without gaps, and refuse a second active attempt of a node, a second unfinished run of a task and two
  unfinished runs in one tree.
- MUST NOT decide which move is allowed, change what is finished, or put 0 for missing data.

**Content** (`domain/nodes`)

- MUST return from `Put` only when the bytes would survive a crash, and refuse bytes that no longer match their
  digest.

**Runtime** (`domain/executors`)

- MAY send any number of events and not know a cost.
- MUST end with exactly one result, name what actually ran, stop the whole process tree on cancel, and report as
  unavailable what it does not know.
- MUST NOT publish artifacts, change statuses, or judge success by an exit code.

**Tasks** (`domain/nodes`)

- MAY create a task folder and change the fields it knows.
- MUST keep everything it does not know, refuse to write a file that changed after it was read, and match a task id
  exactly, on a case-insensitive disk too.
- MUST NOT put Reel's own data into Jig's files.

**Source** (`domain/nodes`)

- MAY cache by commit.
- MUST take the content from the commit alone, refuse a name that may come to mean another commit, say when there is
  no such commit, refuse unknown and repeated fields, and name the file and the field in an error.
- MUST NOT read the working tree, reach the network, run hooks or filters, or decide which process is allowed: that
  is `domain/process`.

## Example

`adapters/store/sqlite` refuses a change of a finished row with a trigger, although `domain/nodes` never asks
for one: its test writes plain SQL past the domain.

## Rationale

The rules about moves live in one place, `domain/nodes`; the store is the last guard of the history. Exit codes
and zeros of the agent CLIs are not to be believed (feature-cli-capabilities). A project must be able to go back
to Jig without loss.
