---
id: adr-20261222-reel-looks-like-a-trace
type: adr
status: accepted
date: 2026-12-22
domains: []
paths:
  - "adapters/delivery/**"
summary: "The approved look, Trace: a dense route table with a time bar in every row, the decision pinned below, two themes, bundled Roboto fonts, New task as a page."
---
# The interface looks like a trace: a dense route table with a time bar in every row

## Context

The prototype canvas fixes what each screen does and left the look for the start of the interface work
(adr-20261222-the-prototype-fixes-what-screens-do-not-how-they-look). That work starts with the observation
screen. The owner compared mockups and approved this look on 2026-12-22.

Source of the mockups: the canvas https://claude.ai/artifact/6wyuuU3ZTiG5WNkePizujv, private to the owner. What
interface code needs from it is in convention-interface-style, so the code can be written without the canvas.

## Decision

- The style is "Trace": a run is a dense table of its route, and every row, a stage or an attempt, carries a bar on
  one common time scale. A decision that waits for the person is pinned to the bottom of the screen.
- There is a light and a dark theme; macOS chooses between them.
- The interface is in English, with the terms of `GLOSSARY.md`.
- Roboto Condensed is the font of the interface, Roboto Mono only of machine text: events, digests, paths, the
  terminal. Both ship inside Reel, because the page never goes to the internet.
- "New task" is a page, not a dialog window: the terminal of the dialog with the agent stands beside the form
  (adr-20261222-every-task-starts-with-an-immutable-brief).
- The prototype still says what a screen does; this decision says how it looks. A mockup adds nothing to the scope of
  a task: accepting a result and the pause on a provider limit are drawn, but no phase 1 task gains them from that.
  Names and data in the mockups are examples; event names come from `domain/journal`.

## Alternatives

- "Outline", a calm list — rejected: it does not show where the time went.
- "Timeline", tracks as in a video editor — rejected: the busiest of the three, and the tracks take much space.
- The earlier light, dark and "cockpit" looks — rejected: the owner did not like their look and density.
- The system's fonts, as first planned for the observation screen — replaced by the approved ones. Loading fonts from a
  service — rejected: the page never goes to the internet.
- "New task" in a dialog window — rejected: the form and a terminal do not fit in it side by side.

## Consequences

- Where time went, and what waits for the person, is visible without opening anything.
- A dense table needs its own layout for a narrow window.
- Two font families with Cyrillic are built and updated with Reel: tasks may be written in Russian.
- Every colour is chosen and checked twice, once per theme.
- A screen without a mockup is built from the same rules.
