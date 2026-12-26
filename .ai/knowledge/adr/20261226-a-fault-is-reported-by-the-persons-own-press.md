---
id: adr-20261226-a-fault-is-reported-by-the-persons-own-press
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - "domain/report/**"
  - "adapters/delivery/laravel/handlers/report/**"
  - adapters/delivery/laravel/resources/js/components/FaultReport.vue
  - "cmd/reel/osname*.go"
summary: A fault report is a closed set of fields Reel computes on request and keeps nowhere; the person reads and edits it and opens the GitHub issue themself, and Reel sends nothing.
reviewed_at: 2026-12-26
---
# A fault is reported by the person's own press, from a report of closed fields

## Context

People other than the owner use Reel and need a way to say that it failed. The spec says Reel sends nothing out about its
own use, and a report must hold no code, task text, key or path. Jig has no such thing: Jig does not have this.

## Decision

- The report is made of closed fields, which Reel computes when the page asks and keeps nowhere: the version and build of
  Reel, the system (`macOS 15`), and for a stage its id, its runtime with the version, and the kind of its last failed
  attempt. `report.Input` has no field for free text; what an error said (`Failure.Message`), paths, tasks and keys are
  never read. Each field passes a strict form or a closed list, else it is `unknown` (a stage a project named itself:
  `custom`).
- The title of the issue is made of those fields alone, never from the person's edit.
- The person reads the text in a field on the page, edits it, and presses a link to a new issue of the repository on
  GitHub, which their browser opens. Past 6000 characters of the whole link they copy the text instead.
- Reel checks the edited text for a key, their home folder, their user name and path marks, and warns; it forbids nothing.
  The text of the edit is sent to Reel's own daemon for the check and is never stored or logged.
- Reel itself calls no service: there is no route that sends a report.

## Alternatives

- A report made of the error's message, cleaned — rejected: that nothing leaks cannot be shown by a test.
- An issue created through the API with the token of `gh` — rejected: Reel would write outside by itself.
- Only a button "Copy" — kept as the fallback: worse to use.

## Consequences

- A report that was sent cannot be taken back; the closed fields and the text the person sees are the protection.
- An issue is public, and what it said stays in its history after an edit. The page says that anybody can read it.
- The edit lives in the tab alone (an exception in `ARCHITECTURE.md`).
