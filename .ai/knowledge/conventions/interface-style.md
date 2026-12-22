---
id: convention-interface-style
type: convention
status: active
domains: []
paths:
  - "adapters/delivery/**"
summary: "Rules and values for interface code: status shapes, meaning and values of colours in both themes, missing data, contrast, type, sizes, breakpoints, buttons and error texts."
---
# How the interface looks

## Practice

The look is decided in adr-20261222-reel-looks-like-a-trace. Interface code takes colours and sizes from here, under
these names, and never writes a colour value into a component.

### Statuses

- A run has three statuses in three shapes: execution is a circle, evaluation a shield, acceptance a flag. They stand
  side by side, always in this order, and are never merged into one mark. A list may leave out those that say nothing
  yet. This fixes the shapes, not which task builds them.
- The words are those of `domain/nodes`. An unknown outcome is a triangle in place of the circle.
- Colour never stands alone: a shape and a word are beside it.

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

| Name | Light | Dark | Use |
|---|---|---|---|
| `--bg` | `#EDF0F5` | `#0F1522` | frame around the work area |
| `--pane` | `#FFFFFF` | `#171F2F` | work area |
| `--sunk` | `#EEF1F6` | `#111827` | table headers, second plane |
| `--raise` | `#FFFFFF` | `#243048` | buttons, fields, menus |
| `--sel` | `#E2E9F8` | `#24345A` | selected, hovered |
| `--line` | `#DBE0E9` | `#263148` | dividing lines |
| `--line2` | `#B9C2D2` | `#414F6E` | borders of buttons and fields |
| `--ink` | `#131A2A` | `#E9EDF6` | main text |
| `--ink2` | `#465067` | `#AEB8CE` | secondary text |
| `--ink3` | `#5D677C` | `#97A2BB` | captions |
| `--acc` | `#2450C8` | `#7DA0FF` | action: main button, link, focus |
| `--onacc` | `#FFFFFF` | `#0B1430` | text on `acc` |
| `--run` | `#0B7285` | `#4CC3D9` | running |
| `--wait` | `#8F4E00` | `#FFBE55` | waits for the person |
| `--waitbg` | `#FFEFD2` | `#3A2C12` | background of waiting |
| `--fail` | `#BE2A3B` | `#FF7F8C` | error |
| `--failbg` | `#FDE9EA` | `#3B1C26` | background of an error |
| `--ok` | `#13774A` | `#5FD39B` | checker passed, accepted |
| `--unk` | `#7E3A9C` | `#D197EA` | unknown |
| `--unkbg` | `#F5EAF9` | `#33203F` | background of the unknown |
| `--clip` | `#7C879B` | `#6B768C` | bar: work done |
| `--clipr` | `#0897AE` | `#17A2B8` | bar: running |
| `--clipf` | `#D14B5B` | `#C95363` | bar: failed |
| `--clipw` | `#C98410` | `#BD8420` | bar: waiting |
| `--term` | `#131A2A` | `#0A0F1A` | terminal |
| `--termink` | `#DCE3F2` | `#DCE3F2` | text in the terminal |

- Text has a contrast of at least 4.5:1 on every background it stands on, time bars at least 3:1. A new or changed
  colour is measured in both themes.
- Measured 2026-12-22: text passes on every background above. Bars pass on `--pane`, but not all on `--sel`, the
  selected row: light `--clip` 2.98, `--clipr` 2.85, `--clipw` 2.54; dark `--clip` 2.68, `--clipf` 2.86. Light `--clipw`
  is also 2.71 on `--bg` and 2.73 on `--sunk`.

### Type

- `--font-ui`: 'Roboto Condensed', 'Arial Narrow', sans-serif; weights 400, 500, 600, 700.
- `--font-mono`: 'Roboto Mono', ui-monospace, monospace; weights 400, 500; only for events, digests, paths and the
  terminal.
- Both are served by Reel itself, with Latin and Cyrillic. No page loads anything from the internet.
- Digits have one width everywhere (`tabular-nums`); numbers in a column are aligned right.

| Text | Size / weight |
|---|---|
| screen title | 16 / 600 |
| question to the person | 15 / 600 |
| everything else | 14 / 400, line 1.4 |
| name, block title | 14 / 600 |
| label on the time scale or at a field | 12.5 / 400 |
| reading an artifact | 15 / 400, line 1.6, up to 68 characters |
| machine text | 12.5 |

### Sizes, in px

| What | Size |
|---|---|
| spacing | 4, 8, 12, 18, 24; screen margin 18 |
| button and field, `--control-height` | 28; the main ones in a narrow window 36 |
| route row, table row, screen header | 30, 32, 46 |
| rail, list | 48, 256 |
| radius of a button and a field, `--radius-control` | 5 |
| radius of an answer option, `--radius-option` | 6 |
| radius of a menu and a window, `--radius-overlay` | 8 |

- Areas of the screen are divided by lines and planes, not cards: no radius, no shadow. A shadow belongs to menus,
  windows and notifications only.
- Below 1100 the list hides behind a button. Below 720 there is one column, the rail moves to the bottom, and the time
  bar goes under its row.
- A running bar grows once a second; a question slides in from the bottom in 160 ms. With "Reduce motion" on, both are
  in place at once.

### Actions and words

- A screen has one main button, the blue one.
- A decision looks the same everywhere: the question, numbered options, the recommended one already chosen, a line for
  an answer of one's own. Digits choose, Enter answers.
- A button names its action: "Add to queue", not "OK".
- An error says what happened, then what to do: "Give the task a title. It names the run and the pull request."
- English, terms of `GLOSSARY.md`, sentence case.

## Example

A finished run without a checker shows a grey circle "Completed", a dashed grey shield "Not verified" and an outlined
grey flag "Not accepted yet". Nothing in it is green. If its CLI reported no usage, its tokens read "no data".

## Rationale

- Execution, evaluation and acceptance answer different questions; one mark for all three would pass "it ran to the
  end" off as "it is good" (adr-20261221-success-is-a-checker-and-numbers-stay-apart). Green has to be earned for the
  same reason.
- Amber works only while it is rare: whatever is amber has an answer to give or a time to wait for.
- The values live here because the canvas is private and there is no interface code yet. Once a stylesheet holds them,
  it is their one source, and the change that adds it replaces the values here with a link to it.
