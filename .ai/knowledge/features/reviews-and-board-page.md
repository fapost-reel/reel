---
id: feature-reviews-and-board-page
type: feature
status: active
domains: []
paths:
  - "adapters/delivery/laravel/handlers/reviews/**"
  - adapters/delivery/laravel/resources/js/pages/Reviews.vue
  - adapters/delivery/laravel/resources/js/components/AskedReviews.vue
  - adapters/delivery/laravel/resources/js/components/OpenPulls.vue
  - adapters/delivery/laravel/resources/js/components/CardBoard.vue
  - adapters/delivery/laravel/resources/js/review.ts
  - adapters/delivery/laravel/resources/css/reviews.css
summary: What the page of reviews and the board shows, why it decides nothing and counts nothing itself, and how it keeps old or unread records from looking fresh.
reviewed_at: 2026-12-31
---
# The page of the reviews and the board

## What

`/projects/{project}/reviews`, "Reviews" in the rail, says what goes on with people outside Reel, in three cards:

- **Reviews asked of you**: the pull requests of others that the person was asked by name to review, by whose turn it is ("To review", "With the author",
  "Not known", "Done"), the longest wait first.
- **Your pull requests**: those of the project's runs that are open, each with its rounds, whose turn it is and the stages outside that go on.
- **Your cards**: the cards of the issues that runs carry, in the columns of the team's board.

The route of a run says the same at its stages outside: the rounds and whose turn it is at the stage that ends with the approval, the card at the stage the run
is at or came to last.

## Why

The three are read by three loops and were seen only on the page of one run, and a request to the person nowhere but in a notification.

## Constraints

- Nothing is decided here. A question about a card leads to the page of its run, a request to the forge. So the page has no button that changes
  anything, and `acts.ForPerson` does not know the requests: a review waits for the person on the forge, not for a press in Reel, and the rail counts none.
- It counts nothing itself. The rounds come from `runs.WithRounds`, the stages from `runs.OutsideOf`, a card from `runs.CardOf`, whose turn it is from
  `resources/js/review.ts`: the page of the run uses the same.
- Requests belong to a repository and are kept under the folder that found them first, so `nodes.IncomingHere` knows them by the address of the pull request. What
  the folder found since it has its origin counts too, or a repository that was renamed would show none. Those to another account are left out.
- For the same reason the page listens to every project, and gathers what it hears for a second (`pause`).
- "Nobody waits for your review" is said only where the forge was read as the account in use and no source is silent, since a request may come from the channel
  alone. A source that is silent is named with the reason and since when, and what is known stays. A channel of which nothing was ever recorded is not mentioned:
  most teams have none.
- Once the default branch describes another board than the one the person allowed, or none that Reel can take, no card is read and nothing records that. The page asks for
  that text when it opens, as the settings do, and says which of the two it is: only a board that is there can be allowed. It is not asked again while the page is open.
- A section that may not have the token it asks for, though it was allowed, is a board that is not read: that is recorded, with the reason, and said after a day
  (adr-20261230-a-board-of-github-projects-moves-with-the-token-of-gh).
- A card to which the board gives no one place is said at the first look and in other words than a silent board: the board answers (`unread` in `resources/js/board.ts`, feature-reel-run).
- A board that was allowed with its sending is on no branch yet. While the section that was sent last may still come there, the page says so and links to its pull request
  (adr-20261229-a-board-is-set-up-on-the-page-with-the-token-before-the-text).
- While git is held off the project no loop looks at it, and none of them records that. The page says it itself, or old records would look fresh.
- No card is lost: a column the board does not list gets a place of its own, and so does a card that was not read yet. One that nothing has led since the person allowed the
  board stands under "Not followed yet", since Reel will not read it until something does. Finished ones are counted.
- A folder that is gone has no tasks for Jig, and every card would be finished; so the folder is looked at first.
- What fails, fails in its place: a reading of the reviews that cannot be opened, or a board that cannot be read, leaves the rest of the page.
- Bots are nobody's turn. The rounds and whose turn it is stop where the forge was last read; how long a request or a stage waits goes on. While the beginning of one
  wait is not known, the longest of several is "no data".

## Known limits

- The page shows the last 20 requests that are over.
- A closed task shows when the window gets the focus: Jig writes no event of it.
- Reel reads no reviews on GitLab yet. The page of such a project says so in place of the requests and the rounds.

## Decisions and rejected alternatives

- A count of the requests in the rail — rejected: its counts are what waits for a press in Reel, and one number of two kinds says neither.
- Moving and answering cards here — rejected: the question needs what the page of the run shows around it.
- The board of the queue with these columns — rejected: those columns are priorities the person arranges, these are the team's and only read.
