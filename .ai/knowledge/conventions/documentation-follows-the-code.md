---
id: convention-documentation-follows-the-code
type: convention
status: active
domains: []
paths:
  - "docs/**"
  - "adapters/delivery/laravel/resources/js/pages/**"
  - domain/settings/settings.go
  - adapters/delivery/tools/tools.go
  - cmd/reel/cli.go
  - VERSION
  - CHANGELOG.md
  - "adapters/delivery/laravel/resources/js/components/Queue*.vue"
  - adapters/delivery/laravel/resources/js/queue.ts
  - adapters/delivery/laravel/handlers/queue/queue.go
  - domain/process/defaults/process.yaml
  - domain/nodes/autopilot.go
  - domain/lead/merge.go
  - domain/reach/reach.go
  - adapters/sandbox/seatbelt/profile_darwin.go
  - adapters/sandbox/seatbelt/proxy.go
  - adapters/sandbox/seatbelt/owner_darwin.go
  - adapters/runtime/claude-code/token.go
  - adapters/runtime/claude-code/command.go
  - adapters/secrets/keychain/keychain_darwin.go
  - adapters/runtime/claude-code/issue.go
  - adapters/runtime/claude-code/talk.go
  - adapters/trees/apfs/trees_darwin.go
  - adapters/trees/apfs/fill_darwin.go
  - domain/secrets/claudecode.go
  - domain/nodes/send.go
  - domain/nodes/trust.go
  - domain/nodes/findings.go
  - domain/nodes/conflict.go
  - "adapters/delivery/laravel/resources/js/components/**"
  - "adapters/delivery/laravel/resources/js/*.ts"
  - "adapters/delivery/laravel/handlers/**"
summary: "docs/ changes with the code: the three checks, how to rebuild the reference and give a reason, what review still has to see."
reviewed_at: 2027-01-02
---
# Documentation follows the code

## Practice

- The site for users is `docs/` (Mintlify, English). It changes in the same pull request as what it describes.
- `internal/verifymap/docs_test.go` holds three things:
  - `docs/reference/` is what the code says: the commands of `reel help`, the settings of `settings.All()` with their
    `About`, the tools of `reel mcp`. Never edit these pages; rebuild them:
    `REEL_DOCS=write scripts/in-turn go test ./internal/verifymap -run TestTheReferenceIsWhatTheCodeSays -count=1`.
  - Every page of Reel is in the `covers` of a page of `docs/` or in `docs/undescribed.txt`, which only gets shorter.
  - A change of a file that a page covers changes that page too, or adds a file `docs/unchanged/<task-id>.md` with a
    line `- pages/queue: <why the page still holds>`. Only a file the change itself adds counts.
- A new page starts from `docs/templates/page.mdx` and goes into the navigation of `docs/docs.json`.
- What the checks do not catch, so review looks for it: a page that says the wrong thing; a change in a file no page
  lists, such as a shared component or a handler in Go; a condition that holds only now and then and no page tells.
- Before a release an agent rereads the pages named in `docs/unchanged/` and deletes those files.

## Example

A pull request gives a button of the queue another class. It changes `QueueCard.vue`, which `docs/pages/queue.mdx`
covers, and adds `docs/unchanged/REEL-200-button-class.md`: `- pages/queue: the look of a button alone`.

## Rationale

Nobody remembers which page told of what they changed. A digest of the covered files written into the page was
rejected: a pull request behind `main` would merge green and turn `main` red, and two pull requests on one page would
always conflict. A trailer of the commit was rejected: nothing can check it before the commit.
