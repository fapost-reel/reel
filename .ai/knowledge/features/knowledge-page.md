---
id: feature-knowledge-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/knowledge/**"
  - adapters/delivery/laravel/resources/js/pages/Knowledge.vue
  - adapters/delivery/laravel/resources/js/components/KnowledgeDocument.vue
  - adapters/delivery/laravel/resources/js/components/SentDecisions.vue
  - adapters/delivery/laravel/resources/js/knowledge.ts
  - adapters/delivery/laravel/resources/css/knowledge.css
  - domain/knowledge/about.go
  - adapters/delivery/laravel/resources/js/components/KnowledgeInForce.vue
  - adapters/delivery/laravel/resources/js/prose.ts
  - "adapters/delivery/laravel/resources/js/components/Prose*.vue"
  - adapters/delivery/laravel/resources/js/components/KnowledgeEdit.vue
summary: "What the knowledge page promises: the documents in force are read and edited there, a verdict or an edit goes out for the text that was read, how marks and edits are kept and fall, and what the page does when GitHub is silent."
reviewed_at: 2027-01-02
---
# The knowledge page

## What

`/projects/{project}/knowledge` has two tabs. "In force" is what the stages are given: a tree of the global documents and a shelf for each folder, the document
chosen drawn to be read, and a search over all their words. "To approve", with its count, is what waits for a person's decision on the default branch: proposed documents by domain, and linked
files that changed after they were approved. The person reads each whole, sees which files it binds, marks a verdict on each and
sends all marks with one press. A document in force is edited in its place: its text in a field, then the difference, and from there alone the press that sends it. Jig has no such page: its skill `jig-accept` shows the documents in a conversation. How a set is judged,
sent and merged is in feature-knowledge and adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does; how an edit is, in
adr-20270102-a-person-edits-knowledge-in-force-on-its-page.

## Why

A document that comes into force steers every later run, so the person has to have read exactly the text that is approved. All else on
the page follows from that.

## Constraints

- Both tabs come from one reading of one commit, whole: about 100 documents are 1.5 MB and 0.2 s on the person's own Mac.
- "In force" is drawn by `prose.ts`, which knows what these documents use and leaves all else the text it is; nothing becomes markup. A link leads to another document in
  force or to the web, else it is words. The front matter is not shown, what it binds is.
- A mark carries `shown`, the fingerprint of the text that stood on the page. The page sends it back untouched, and nothing works it out anew.
- One rule, `settle`, judges the marks after each reading: one falls when its document is gone, is another text, is held by an earlier set
  or no longer takes that verdict, and the page says which fell and why. A refused sending, a live message and a reload have no rule of their own.
- A verdict is offered only on the document and the text the person went to (`met`). A reading may change that text, or put another document in the
  place of one that waits no more, while the person looks elsewhere. The bar, always in sight, says so and leads to the new text. A list of the ways a
  text can change was tried first and missed one.
- So the buttons stand in the row of the open document alone, by the owner's choice: a press needs no way to the bottom, and no row offers a verdict on a
  text that is not read. In a narrow window they stand in the bar. The other rows say their mark in a word.
- The marks are kept in the browser's tab, since the page reloads by itself when Reel restarts.
- When GitHub is silent the page keeps the newer reading and the marks, and sends nothing. An older reading never takes a newer one's place.
- An `origin` of no forge Reel knows is not a silent forge: the page says so, shows the branch as this Mac has it, points at the
  level Commit and offers nothing to try again. Its reading takes the place of a fetched one, though it is older.
- `Shown` covers the linked file, so a proposal that links one shows it whole too. What is no UTF-8 text cannot be shown word for word,
  and is offered no approval.
- The verdicts on offer are those `Decide` takes for the document alone, so the page holds no second copy of the rules. `Decide` approves no link
  that YAML and the line reader read differently: the page would not have shown the file a stage is given.
- "Decide again" and "Edit again" pass over the set they were pressed on and those before it, by its id, which the page sends. A set made later holds the document again, also where the page has
  not read it yet: the engine refuses (`nodes.HoldsStill`), so that a page that is behind opens no second pull request.
- A document an earlier set holds has no buttons until "Decide again" is pressed; one of a set under way has none at all.
- The text of an edit is kept in the browser's tab too, until the default branch holds it or the person discards it, and not only until it is sent: a sending may fail long after
  the press. One rule, `stands`, says whether it can be sent: the document is gone or takes no edit, an earlier set holds it, its text is another by now, or none of these.
- An edit over a text that somebody changed meanwhile is sent only after "Compare with the text of now". What the edit would take away of theirs stands there as removed lines,
  however long the text is: where the lines that differ are too many to compare, all that went stands before all that came (`diff.ts`).
- The handler gives the front matter as a text (`head`), not as a length: Go counts bytes and the page does not, so a length would cut elsewhere where it holds Cyrillic.
- `bootstrap` takes `decisions.*.text` out of the framework's trimming of posted text, which took the last line break of a document without a word. A new field that carries a document
  has to be taken out too.
- `knowledge.fixture.json` is the handler's answer, held to it by a Go test and read by the tests of the page: a renamed field turns one of them red.

## Known limits

- A change of the default branch that Reel is not told of, a merge of its own runs among them, is seen when the window gets the focus again
  or the page is reloaded. The comparison at the sending holds either way.
- A first copy of a repository that takes over a minute is not finished by a reading of the page, which then says that GitHub did not answer. A run of
  the autopilot makes it.
- Marks are one tab's: another tab does not see them.
- A refusal of the whole set, such as knowledge that would break, comes only when it is sent.
- The front matter cannot be edited here, and neither can a document that links a file, is not UTF-8 or has carriage returns; the page says why. No document is made or removed here.
- The edit of a pull request Reel left open because its document was changed meanwhile holds nothing. The line above the tabs tells of it until the text was compared anew; the old pull
  request is the person's to close.
- A proposal cannot be edited here, and the decision it names in `supersedes` is not retired; the page says that both stay in force.
- The page of a demo reads nothing, since a demo has no leader.

## Decisions and rejected alternatives

- The verdicts in the bar at the bottom, and as outlined or square buttons in the row — tried and rejected by the owner, 2026-12-27: the first is far from
  the document, the others draw all the attention.
- Sending each verdict at once — rejected by the owner, 2026-12-24: one press, one pull request.
- A question before the page is left with marks — rejected: they are kept, and a reload Reel makes itself could not ask.
- The text of a proposal drawn as Markdown — rejected: what is approved is the source, and a drawn text hides parts of it. What is in force is read, not approved, and is drawn.
- A question before "Discard the edit" — left out: the button stands apart, names what it does and is there only once something was written.
- A third tab for the pull requests of knowledge — put off with the owner, 2026-12-27: one set is under way at a time, and a line above both tabs names it.
