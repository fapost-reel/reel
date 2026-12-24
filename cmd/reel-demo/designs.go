package main

import (
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// The two ways a design waits at its gate: the first time, and again after an answer.

const discovery = "# Discovery\n\nOrders are found by number only. Support asks for them by the buyer's name, mail and product.\n"

// searchDesign is long on purpose: the page shows a design whole, with long lines and code.
const searchDesign = `# Search orders by anything a buyer remembers

Support gets calls from people who do not have their order number. Today the only way to find an order is by that number, so support asks a developer to query the database, and the buyer waits for hours. This design adds one search field that matches the buyer's name, mail address, phone and the names of the products in the order.

## What changes for people

- Support types a few letters in one field and gets the newest matching orders first.
- A result shows the order number, the date, the buyer, the total and the matching words, so the right one is told apart without opening it.
- Nothing changes for buyers, and no page of the shop becomes slower.

## Approach

A table of its own holds one row of searchable text for each order. It is written in the same transaction as the order, so the search never shows an order that is not there and never misses one that is.

We do not query the orders, buyers and products at once on each keystroke: that join reads three tables whole, and on a shop with a few hundred thousand orders it takes seconds.

` + "```sql\nCREATE TABLE order_search (\n    order_id   INTEGER PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,\n    buyer      TEXT NOT NULL,\n    contacts   TEXT NOT NULL,\n    products   TEXT NOT NULL,\n    updated_at TEXT NOT NULL\n);\nCREATE VIRTUAL TABLE order_search_words USING fts5(buyer, contacts, products, content='order_search', content_rowid='order_id', tokenize='unicode61 remove_diacritics 2', prefix='2 3 4');\n```" + `

## Writing the text

1. Placing an order writes its row together with the order.
2. A change of the buyer's name or contacts rewrites the rows of that buyer's orders.
3. A renamed product does not rewrite old orders: an order says what was bought under the name it had then.
4. Deleting an order removes its row with it.

Contacts are stored as they are typed and, for phones, once more with the digits alone, so that "+44 20 7946 0958" is found by "7946 0958" and by "79460958".

## Reading

The field sends a query after the third character and at most four times a second. The newest 50 matches are returned; a longer list says so and asks for more words.

` + "```go\n// Search returns the newest orders whose words begin with every word typed.\nfunc (s *Store) Search(ctx context.Context, typed string, limit int) ([]Match, error) {\n    words := prefixes(typed)\n    if len(words) == 0 {\n        return nil, nil\n    }\n    return s.query(ctx, matching, strings.Join(words, \" \"), limit)\n}\n```" + `

## Filling what is there

Orders placed before this change have no row. A migration creates the empty tables, and a job fills them in batches of 500, oldest last, so that recent orders are found within the first minute.

- The job is safe to start twice: it writes only rows that are missing.
- It can be stopped and started again, and goes on where rows are missing.
- Until it ends the search says "older orders are still being added" above its results.

## Who may search

Only people with the support role. Every search is written to the audit log with the person and the words, because a search by mail address is a read of personal data.

## Failures

| What fails | What happens |
|---|---|
| Writing the search row | The order is not placed either: the two are one transaction, and the buyer is told to try again. |
| The fill job stops | The page keeps saying that older orders are being added, and the job's log says which batch failed. |
| The index is damaged | The index is rebuilt from order_search with one command; orders are not touched. |

## Alternatives

A search service outside the database was considered. It is faster on millions of rows, but it is a second system to run, to back up and to keep in step, and the shop has a few hundred thousand orders.

Matching with LIKE on the existing tables needs no migration, and is as slow as the join.

## Tests

- A new order is found by each of its parts, and by the first letters of each.
- A buyer's new mail address finds old orders, and the old address no longer does.
- A phone is found with and without spaces.
- The fill job started twice writes each row once.
- A person without the support role is refused, and nothing is written to the audit log.
- A search of a quarter of a million orders answers within 100 ms on the reference machine.

## What we watch after the release

- How long a search takes, as the middle value and the slowest of a hundred. A slowest above half a second is looked into the same week.
- How often a search returns nothing. Many empty searches mean that people type something the rows do not hold, such as a voucher code or the name on a parcel.
- How often support still asks a developer for an order by hand, which is the number this change is meant to bring to zero.

## Questions from support, answered here

Support asked whether a buyer who changed their name is still found under the old one. They are not: the row holds the present name, and the order's own page shows the name it was placed under.

Support also asked for the search to forgive typing mistakes. It does not: the first letters of a word are enough, and guessing at more would put strangers' orders above the one that is wanted.

## Out of scope

Searching by the amount, by the date range and by the address of delivery. Each needs its own field on the page, and none was asked for.

## Rollout

The page shows the field only once the fill job has started. Removing the field again leaves the two tables in place; they can be dropped by a later migration.

## Gate questions

### How long are the words of a search kept in the audit log?
A search by mail address is a read of personal data, and the log itself holds that address.
- 90 days
- One year
- As long as the order is kept
Recommended: 90 days, long enough to answer a complaint and short enough to hold little

### Should the search also match notes that support wrote on an order?
Notes are free text and sometimes name other people.
Recommended: No, notes stay out until someone decides who may read them
`

// searchSettled is the design after its check, which it settles finding by finding.
const searchSettled = searchDesign + `
## Design check

- 1 | changed | the fill job takes a lock, so that two of them cannot write one batch
- 2 | rejected | the audit log is written by the existing middleware, which already refuses before it logs
`

const searchCheck = "---\nfindings: 2\n---\n# Design check\n\n## Findings\n\n" +
	"1. Two fill jobs started at the same moment both see a row as missing and one of them fails.\n" +
	"2. A refused search may still be written to the audit log with its words.\n"

const billingDesign = `# Bill a company once a month

Companies that order often want one bill for the month instead of one for each order.

## Approach

An order of a company with monthly billing is marked as not billed. On the first day of a month a job makes one bill of the marked orders of the month before and sends it.

## When the bill is made

At 06:00 on the first day of the month, in the time zone of the shop.

## Cancelled orders

An order cancelled before the bill is made is left out. One cancelled later becomes a credit line on the next bill.

## Sending

The bill goes to the address the company gave for bills, as a PDF.

## Gate questions

### What happens to a company that has not paid last month's bill?
Recommended: It keeps monthly billing, and support is told

### Who may switch a company to monthly billing?
- Support
- An administrator
Recommended: An administrator
`

var billingAgain = strings.NewReplacer(
	"At 06:00 on the first day of the month, in the time zone of the shop.",
	"At 06:00 on the third day of the month, so that orders delivered late in the month are settled first.",
	"The bill goes to the address the company gave for bills, as a PDF.",
	"The bill goes to the address the company gave for bills, as a PDF with the orders listed by cost centre.",
	"## Cancelled orders\n\nAn order cancelled before the bill is made is left out. One cancelled later becomes a credit line on the next bill.\n\n", "",
	"## Gate questions", "## Cost centres\n\nAn order may name a cost centre. The bill groups its lines by it.\n\n## Gate questions",
).Replace(billingDesign)

// atGate is a T3 run that waits for a yes to its first design, which was checked and settled.
func (d *demo) atGate(r repository) error {
	run, err := d.autoClass(r, nodes.Stops, "search-orders", "Search orders by what a buyer remembers", process.T3)
	if err != nil {
		return err
	}
	return d.stages(run.ID,
		done(artifacts.Discovery, discovery), done(artifacts.Design, searchDesign),
		done(artifacts.PlanCheck, searchCheck), done(artifacts.Design, searchSettled),
	)
}

// atGateAgain was answered at its gate, and waits with the design written after the answer.
func (d *demo) atGateAgain(r repository) error {
	run, err := d.autoClass(r, nodes.Stops, "monthly-bill", "Bill a company once a month", process.T3)
	if err != nil {
		return err
	}
	if err := d.stages(run.ID,
		done(artifacts.Discovery, discovery), done(artifacts.Design, billingDesign),
		done(artifacts.PlanCheck, "---\nfindings: 0\n---\n# Design check\n\nNothing to change.\n"),
	); err != nil {
		return err
	}
	var gate nodes.Gate
	if err := d.store.Read(d.ctx, func(tx nodes.Tx) (err error) {
		gate, err = nodes.GateOf(tx, run.ID)
		return err
	}); err != nil {
		return err
	}
	text, err := gate.Text(d.ctx, d.engine.Content)
	if err != nil {
		return err
	}
	if err := d.pause(); err != nil {
		return err
	}
	choices := []artifacts.Answer{{ID: "Who may switch a company to monthly billing?", Choice: "Support"}}
	if err := d.engine.AnswerDesign(d.ctx, run.ID, artifacts.Digest(text), choices, "Companies ask for their cost centres on the bill."); err != nil {
		return err
	}
	if _, _, err := d.engine.Activate(d.ctx, r.ID, run.ID); err != nil {
		return err
	}
	return d.stages(run.ID, done(artifacts.Design, billingAgain))
}
