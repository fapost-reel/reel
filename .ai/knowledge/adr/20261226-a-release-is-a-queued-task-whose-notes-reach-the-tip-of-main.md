---
id: adr-20261226-a-release-is-a-queued-task-whose-notes-reach-the-tip-of-main
type: adr
status: accepted
date: 2026-12-26
domains: []
paths:
  - domain/lead/plan.go
  - domain/lead/prepare.go
  - domain/lead/release.go
  - domain/lead/release_run.go
  - domain/lead/hold.go
  - domain/lead/merge.go
  - domain/nodes/release.go
  - domain/nodes/again.go
  - domain/nodes/send.go
  - "domain/release/**"
  - domain/process/release.go
  - domain/artifacts/release.go
  - adapters/runtime/ship/releases.go
  - adapters/runtime/ship/ship.go
  - domain/lead/release_rules.go
summary: "A release is Jig's queued task release-notes-<date> on Reel's own route: a person gives the number and one yes, Reel holds its other merges, and nothing is sent or merged once the default branch moved past the notes."
reviewed_at: 2027-01-01
---
# A release is a queued task whose notes reach the tip of the default branch

## Context

Reel ran single tasks and had no word for what goes out together. Planning a release was Jig's skill `jig-release`: an agent
picked the tasks, chose the number before they were merged, wrote the notes, and only `jig task ship` held a release back
when the default branch had moved past them. After the cutover no such skill runs, and the autopilot merges several times an
hour, so a list of changes written by hand is old before it is read. The owner approved the design of `plan-a-release` on
2026-12-26, with every gate question as recommended and the whole of it in one task.

## Decision

**The plan is Jig's.** A release is a task `release-notes-<date>` of class T2 in the queue, whose waits are the chosen tasks.
Reel keeps no list of its own, so Jig reads a plan as it reads any queue. A project has one open plan. No run starts such a
task but the press on the page Release: the autopilot, "Run a task", `start_task` and `small_fix` refuse.

**What is in it is read from git.** Everything on the first-parent line of the default branch that no release described, asked
of the forge at that moment: not only merges, and not only what was planned. A commit the last notes did not name goes into
the next ones. Where the forge is silent the page says so and nothing is prepared.

**The number comes last and from a person.** The analysis reads the changes and has to ask for the number with a reason. No
mode takes its recommendation. Reel accepts no number that is not later than the last, where both are `X.Y.Z`. The run is
pinned to Reel's own route (`Process.Release`): a project's process file cannot take out the question, a reader or the check, and a
class a stage names counts for nothing.

**The project says how it releases** in `convention-releases` (`Number:`, `Notes:`, `Tag:`, and prose on what raises which part).
Where the default branch has no such document, Reel finds the rules itself and a person writes nothing: the files at the top that hold
the last number (with no release yet, `VERSION` and the manifests that declare a version), but for those that list the versions of
dependencies, the files named like a changelog, and the
form of the last tag with whether a line of the CI files sets one. What these show in two ways, or not at all (several files, one that only mentions the number, a CI that
both sets a tag and runs on one, a CI file that cannot be read, no tag yet), is chosen among ready answers before the release begins,
and nothing is guessed: a file settles the number only by a line that declares it and no second number, and CI sets the tag only by a command that
does, as far as its line shows a name made anew for each release: `git tag nightly` is asked about. That a person sets it goes without a question only where every mention of a tag in CI is a known look at one; any other mention, a plain `git tag` among them, is asked about. What raises which part is "as in the earlier releases", or the usual rule for a first one. The person
confirms the rules beside the number, and the document goes out with the release after its whole text was shown. Files that leave no doubt
may still mislead Reel, so until a number is given the person can pick another ready answer for any line there. Another run then takes the
place of the one that waits, is told the corrected rules and reads the changes anew: what a run was told never changes, and the number it
recommends was reasoned from it (2027-01-01). The run's agent puts
the file there and Reel refuses any other text than its own. A document an earlier run of the release was told stands while the branch
has none and nothing else is chosen. A document the branch has and Reel cannot follow refuses the release, names what to fix, and is
not written over; only notes written again go on with the text their run was told. The owner's word, 2026-12-28 and 2026-12-31: a form that asked for files and a tag's form was not something to
fill in by hand.

**Reel checks the notes itself**: every commit is told or left out with a reason, the section stands word for word in the
project's file, and the number stands where the project keeps it.

**Notes reach the tip or nothing is sent.** The branch is asked at four moments: when the page is shown, at the yes, right
before the push and right before the merge. A new commit stops the release; "Add them to the notes" follows with a short run that takes the place
of the first in one transaction, keeps the number the person chose unless the new changes call for another, and is told what was
reported before. The
branch of a release is never brought up to date by itself. `Release-Notes-Through:` in the commit and in the request's text says
what was described, for Jig and for the next release; both read the first such line, so one written by an agent is sent quoted. Reel's
own record of the last release it merged stands before the line, which a squash may lose. The record counts only for the prefix it was made for.

**What proves which commit was the release** is the sent commit on the branch, or the oldest later commit at which the files the release
changed hold exactly what was sent. Where what was sent is known, a commit that brought more than that is listed all the same; one
known only by its `Release-Notes-Through:` line is not. A tag proves only that the release is
tagged, not which commit it was, with tags of one prefix or of several. A number in a title proves nothing: on GitLab it is an issue's, and anybody may write it. Without
proof everything after the notes is listed, the release's own commit too: a list that is too long costs a line, one that is too short
a change nobody hears of. That a release Reel did not merge was merged is recorded on the same proof or on the forge's own answer
about the request, never on a guess.

**One yes sends and merges** the commit that was shown, a raised version included. It is asked again when the commit changes, the
branch moves, a check was left to CI or Reel did not check the work itself. A release waits for a person even where Reel sees no
raise.

**Reel holds its other merges in the project** from the preparation until the release has ended, or until the person has not
answered for as long as the project waits for checks. It is computed from the records alone, so that a restart cannot lose it
and nothing has to be let go by hand. What was held begins its wait for checks anew.

It replaces, for a release alone:

- of adr-20261223-a-raised-version-waits-for-a-person, that the question about a raise comes after the checks;
- of adr-20261223-a-project-has-one-level-and-the-mode-says-who-asks, the two questions of a manual run;
- of adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps, that a manual run starts from the checkout's commit;
- of adr-20261226-a-small-fix-runs-in-a-tree-of-its-own-and-asks-one-yes, that only a small fix has a tree of its own among manual
  runs, and that a raised version is asked about beside the one yes;
- of adr-20261223-a-merge-follows-the-latest-checks-on-an-up-to-date-branch, that a branch that fell behind is brought up to date;
- of adr-20261224-decisions-on-knowledge-travel-as-the-teams-file-does, that a document a person decided on travels in a set of its
  own: the rules of the first release go with it.

## Alternatives

- An epic branch for every release — rejected: it holds back work that is ready. For tasks that must go out together it can come later.
- A record of releases in Reel's own store — rejected: after Reel is detached Jig would not know the plan.
- A number chosen with the plan, as Jig's skill does — rejected: it is chosen before the changes exist.
- Notes appended to the open pull request — left for later: it needs a second kind of update of a branch.
- Letting the autopilot merge while the notes are written — rejected: at several merges an hour the notes are never current.
- A path without a pull request for a project whose number is in the tag only and which keeps no notes — left for later: such a release is
  refused with the reason, for it would change no file.
- A form that asks the person for the files and the tag — replaced (owner, 2026-12-31): Reel reads the files and asks only for a choice.
- A tag set by Reel — rejected: a tag that is sent cannot be taken back, and projects tag in different ways.

## Consequences

- While a release is prepared, finished work of the autopilot waits and keeps its place.
- A merge by somebody else between the last look and the merge itself is not seen: no forge merges only where the branch stands
  still. That commit is told in the next release.
- An older build does not open a store once a release was prepared in it.
- Where the sent commit is no longer at hand, a squashed release stands in the next list as one change more.
- Among tags of several prefixes, a release known only by its line is taken for the other thing's where that thing's tag stands on the same
  commit. If it was ours and our tag was set later still, what was merged between the two is not listed. Counting every such line would
  list in each release of one thing all that the others had released.
- A person sets the tag, by the rule of their project; Reel says when.
