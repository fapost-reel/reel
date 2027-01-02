---
id: adr-20270102-a-person-edits-knowledge-in-force-on-its-page
type: adr
status: accepted
date: 2027-01-02
domains: []
paths:
  - domain/knowledge/edit.go
  - domain/knowledge/set.go
  - domain/lead/decisions.go
  - "adapters/delivery/laravel/handlers/knowledge/**"
  - adapters/delivery/laravel/resources/js/components/KnowledgeEdit.vue
  - adapters/delivery/laravel/resources/js/knowledge.ts
summary: A person edits the text of a document in force on the page Knowledge; the edit is a fourth verdict that goes alone down the road of decisions, its front matter stays Reel's, and a key in an added line stops it.
---
# A person edits the text of knowledge in force on its page, and it travels as a decision

## Context

A wrong line in a document in force could be mended in the file alone: by hand, past the check of the knowledge and past the comparison with
what was seen. The page showed the document and could not change it. A person's decisions on proposed documents already travel a road with both
(adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does). Approved by a person at the gate, 2027-01-02.

## Decision

- **An edit is a fourth verdict, `edit`, beside accept, reject and reviewed**, and goes their road: the same comparison with what was shown, at the
  sending and right before the merge, the same check of the whole knowledge, the same rules of the team, levels and holding. There is no kind of
  change, table or state of a set of its own.
- **It goes alone**: one press, one document, one commit, one pull request. Beside another verdict it is refused.
- **Only the text under the front matter is edited.** The page sends that text, and Reel puts it under the front matter it reads itself. It changes
  there `reviewed_at` alone, and refuses a text after which the front matter would be read as another.
- **Every document in force may be edited, a decision too**, with a line beside the field that a decision that changes is a new document.
  Refused are a document that links a file, one that is not in force, and one the field of a page could not give back byte for byte: not UTF-8, or
  with carriage returns.
- **The person sees the difference before the button that sends.** What they wrote is kept in the browser's tab until the default branch holds it,
  since a sending may fail after the press. A text changed meanwhile by somebody else is sent over only after it was compared anew.
- **A key that touches a line the edit adds stops it**, and one that stood there before does not: an old example of a key must not forbid every later
  edit. The whole new text is searched for that, since a private key is known by its header, which may have stood there already.
- A document is found by its path, and one without an id, as `RULES.md`, is named by its file in the commit and in every refusal.

It extends adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does, whose points hold for an edit as they stand.

## Alternatives

- A kind of change with a road of its own, as for a specification — rejected: a set of decisions and an edit could be under way at once and merge past
  each other, and each would need guards against the other.
- The whole file in the field — rejected: a slip in `paths` or `status` takes a document from the agents without a word.
- Forbidding an edit of a decision — rejected by the person at the gate: small corrections of decisions are made all the time, and a refusal sends
  them to the file, past Reel.
- Writing into the person's working folder — rejected for decisions already: an uncommitted text reaches no agent.
- Joining somebody else's change into the draft by itself — rejected: what nobody saw would be sent.
- Searching the added lines alone — written first and taken back: a real private key put in the place of an example's body passed.
- Several documents in one press — not asked for; the road would take them.

## Consequences

- A build before migration `0046_knowledge_edit` refuses the records: it would make another commit of the same set.
- Of an edit Reel left open because the text was changed meanwhile nothing is held: the person compares and sends again, and closes the old pull
  request themselves.
- The framework trims posted text. The text of an edit is excepted by its name (`decisions.*.text`), and a new field that carries a document has to be too.
- The draft is one tab's. Two tabs may edit one document; the second sending is refused.
