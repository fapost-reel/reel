---
id: convention-interface-style
type: convention
status: active
domains: []
paths:
  - "adapters/delivery/**"
summary: "Rules and values for interface code: status shapes, meaning and values of colours in both themes, missing data, contrast, type, sizes, breakpoints, buttons and error texts."
reviewed_at: 2027-01-01
---
# How the interface looks

## Practice

The look is decided in adr-20261222-reel-looks-like-a-trace. Interface code uses these
names and never writes a colour value into a component.

### Statuses

- A run has three statuses in three shapes: execution is a circle, evaluation a shield, acceptance a flag. They stand
  side by side, always in this order, and are never merged into one mark. A list may leave out those that say nothing
  yet. This fixes the shapes, not which task builds them.
- The words are those of `domain/nodes`. An unknown outcome is a triangle in place of the circle.
- Colour never stands alone: a shape and a word are beside it.
- A stage outside Reel is amber only while the person's word alone is what ends it: one that waits for the approval is not, until no approval can be read. It has no bar: days on the shared scale would leave the work no room.

| Colour | Means | Never |
|---|---|---|
| green `--ok` | "Checker passed" and "Accepted" | any other status: "Completed" is grey |
| amber `--wait` | waits for the person, or a pause with a known end | anything without an answer or a time |
| teal `--run` | running | |
| blue `--acc` | action, link, focus | a status |
| red `--fail` | error, failure, a destructive action | |
| purple `--unk` | unknown; its bar is dashed, and a choice for the person is beside it | a guess |

### Missing data

- Missing data reads "no data", with a dashed underline and the reason in a tooltip. It is never 0 and never blank.
- An incomplete sum says so: "41.2k, 1 attempt no data"; in a narrow cell "41.2k + ?".
- An estimate is marked "estimated".

### Colours

The values, for both themes, are in `adapters/delivery/laravel/resources/css/tokens.css`, their one source. The theme is the system's unless the person
chose light or dark, which the browser keeps (`theme.ts`).

| Name | Use |
|---|---|
| `--bg` | the desk a page's cards lie on, the rail and the list |
| `--pane` | a card, the header, the bar at the bottom |
| `--sunk` | table headers, second plane |
| `--raise` | buttons, fields, menus |
| `--sel` | selected, hovered |
| `--line` | dividing lines |
| `--line2` | borders of buttons and fields |
| `--ink` | main text |
| `--ink2` | secondary text |
| `--ink3` | captions |
| `--acc` | action: main button, link, focus |
| `--onacc` | text on `acc` |
| `--run` | running |
| `--runbg` | background of running |
| `--wait` | waits for the person |
| `--waitbg` | background of waiting |
| `--fail` | error |
| `--failbg` | background of an error |
| `--ok` | checker passed, accepted |
| `--unk` | unknown |
| `--unkbg` | background of the unknown |
| `--clip` | bar: work done |
| `--clipr` | bar: running |
| `--clipf` | bar: failed |
| `--clipw` | bar: waiting |
| `--term` | terminal |
| `--termink` | text in the terminal |

- Text has a contrast of at least 4.5:1 on every background it stands on, time bars at least 3:1. A new or changed
  colour is measured in both themes.
- Measured 2026-12-22: text passes on every background above; bars pass on `--pane`, `--bg`, `--sunk` and `--sel`, the
  selected row. The lowest bar is 3.13.

### Type

- `--font-ui`: 'Roboto Condensed', 'Arial Narrow', sans-serif; weights 400, 500, 600, 700.
- `--font-mono`: 'Roboto Mono', ui-monospace, monospace; weights 400, 500; only for events, digests, paths, patches and
  the terminal.
- Both are served by Reel itself, with Latin and Cyrillic. No page loads anything from the internet.
- Digits have one width everywhere (`tabular-nums`); numbers in a column are aligned right.

| Text | Size / weight |
|---|---|
| screen title | 16 / 600 |
| number on the card of a project | 24 / 600 |
| question to the person | 15 / 600 |
| everything else | 14 / 400, line 1.4 |
| name, block title | 14 / 600 |
| label on the time scale or at a field | 12.5 / 400 |
| reading an artifact | 15 / 400, line 1.6, up to 68 characters |
| machine text | 12.5 |

### Sizes, in px

| What | Size |
|---|---|
| spacing | 4, 8, 12, 18, 24 |
| between cards and at the edge of the screen, `--card-gap` | 18; in a narrow window 12 |
| inside a card, `--card-pad` | 18 |
| button and field, `--control-height` | 28; the main ones in a narrow window 36 |
| route row, table row, screen header | 30, 32, 46 |
| rail, list | 48, 256 |
| radius of a button and a field, `--radius-control` | 5 |
| radius of an answer option, `--radius-option` | 6 |
| radius of a card, a menu and a window, `--radius-overlay` | 8 |

- A page is a desk, `--bg`, with cards on it: every section is a card, `--pane` with a line around it, and `--card-gap` parts it from the next.
  Lines divide only the rows inside a card. Which section is a card is said in `resources/css/cards.css`. Three have a frame of their own in the file of their page: a
  decision, in the colour of waiting (`detail.css`), a project (`projects.css`) and a column of the queue's board, a `--sunk` one, 12 from the next
  (`queue.css`). The header, the tabs of a run and the bar with a page's main button are not cards.
- A card has no shadow. A shadow belongs to menus, windows, notifications and a name of the rail that lies over the page.
- The page never scrolls as a whole: each window in it does, and what says where the person is stays in sight.
- Below 1100 the list hides behind a button. Opened, it lies over the page and covers that button, so it has a Close
  button of its own; Escape and a press beside it close it too. Below 720 there is one column, the rail moves to the
  bottom, and the time bar goes under its row.
- A running bar grows once a second; the block of a running stage moves quietly. With "Reduce motion" on, nothing moves.

### Actions and words

- A screen has one main button, the blue one.
- A choice from a list is `Dropdown.vue`, never the system's `<select>`; it has a search where the list may be long.
- Two views or two tabs of a page are `.seg` beside its title. What is typed on one stays while the other is open.
- An icon of the rail has no tip: under the pointer or the focus it grows into a button with the whole name, over what stands beside it.
- What a row can do beyond its one press is behind three dots, `Menu.vue`.
- What a run and a conversation say alike, that it goes on, waits or is over, has one icon.
- A question before an action that cannot be missed stands in `Window.vue` with `shade`. A press on what can be read opens a `wide` one.
- A decision looks the same everywhere: the question, numbered options, the recommended one already chosen, a line for
  an answer of one's own. Digits choose, Enter answers. At a gate Enter does
  neither: a yes is pressed on its button, and digits choose only while the focus is in the decision. A run's decision has a tab of its own
  (adr-20261227-a-run-is-read-in-tabs-and-decided-on-one); no key answers while it is not shown.
- A button names its action: "Add to queue", not "OK".
- A button that cancels a run says so, never "Close", and asks in its place before it does: `CancelAsk.vue`, at every stop and in the
  header. "Close" only puts a panel, a window or a message away. Checked for every kind of stop by `resources/js/cancel.test.ts`.
- A task's id that a page shows as the name of a row, a card or a run has `CopyId.vue` beside it, never inside another button. "Copied" and a
  refusal lie over the page, so nothing moves; a refusal holds the id selected.
- An error says what happened, then what to do: "Give the task a title. It names the run and the pull request."
- English, terms of `GLOSSARY.md`, sentence case.

### The journal of a run

- It is told in words, newest first: one entry for a stage, with what was made or what went wrong, how long it took and, while it
  runs, what goes on now. What happened in a stage is folded under it. Waits, decisions and the end of a run are entries of their own.
- Every kind of record of a run has a row in `kinds` of `resources/js/journal.ts`. Checked by `handlers/runs/kinds_test.go`, which reads the
  source of what writes records: a new kind without words fails it, and so does a new way to put a kind together.
- `Raw` shows the records as they are written. No text is cut without a way to read the whole by a press and by keyboard.
- The page groups the records, never the handler: they come in parts of 200 and live, and a part may begin in the middle of a stage.
- What failed is read from the verification's own text (`artifacts.FailedNames`). Where a package was left to CI, or was red without the change too, and
  is not named, none is named.

## Example

A finished run without a checker shows a grey circle "Completed", a dashed grey shield "Not verified" and an outlined
grey flag "Not accepted yet". Nothing in it is green. If its CLI reported no usage, its tokens read "no data".

## Rationale

- Execution, evaluation and acceptance answer different questions; one mark for all three would pass "it ran to the
  end" off as "it is good" (adr-20261221-success-is-a-checker-and-numbers-stay-apart). Green has to be earned for the
  same reason.
- Amber works only while it is rare: whatever is amber has an answer to give or a time to wait for.
- The areas were first divided by lines alone. The owner found on 2026-12-28 that sections ran into one another, on the settings and on the page of a run,
  and asked for cards.
- Values stand in the stylesheet only: written twice, they would come apart. Names and meanings stay here, because a
  stylesheet does not say what a colour must never be used for.
