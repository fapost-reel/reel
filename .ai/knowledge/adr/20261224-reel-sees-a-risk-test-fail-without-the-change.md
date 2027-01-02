---
id: adr-20261224-reel-sees-a-risk-test-fail-without-the-change
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "domain/artifacts/**"
  - "domain/nodes/**"
  - "domain/process/**"
  - "adapters/runtime/claude-code/**"
  - "adapters/tasks/jig/**"
summary: Reel runs each risk test on the change and in a copy without the change's code, asks a hotfix for its bug test, repairs what is not proved within the limit of two, and marks a task ready only in an autopilot run that it will merge itself.
reviewed_at: 2027-01-02
---
# Reel sees a risk test fail without the change

## Context

In Jig a task becomes `ready` when each test of its table `What can break` was seen red and then, with the same content, green
over another change. The agent runs `jig verify --files` before it writes the code and Jig records the run. A stage of Reel is
one attempt in which test and code appear together, and what an agent writes about its own runs proves nothing. A
`hotfix` was asked for a test of the bug, and nobody looked whether it named one.

## Decision

- **Reel is the witness, at the verification.** When the project's checks have passed, each risk test the change adds or edits is run
  by itself twice, each time in a copy of the tree: one with the whole change, where it has to pass, and one with the change's code put
  back to the base commit, where it has to fail. The code is the only difference between the two. It is the same proof as Jig's, one content of the test over two states of the
  code, and it is made anew at every verification, so an old proof of a test that was edited since cannot count. So also where
  the checks are not run again (adr-20261224-a-green-result-is-carried-over-documents).
- **The run's tree is never touched.** The copy lies in the attempt's state directory, is made by a command in the sandbox and
  is made anew for each run. The other tree cannot be read from it.
- **What surrounds the test stays as in the change**: `.ai/`, the module's own files, the changed tests of its package, folders of test
  data and packages whose folder ends in `test`. A missing dependency or fixture is therefore no red.
- **Red is the test itself**: its own failure, its process that ended or hung in it, or a build of its own file that fails for the code that was put
  back, which the line says. Code of the base that does not build with what stays, such as a dependency the change raised, is no red. A set-up that failed for another reason, a process killed from outside, a test that did not run and a refusal of the sandbox
  are no proof; the last one is `blocked` and waits for a person, or is left to CI as
  "not proved" where somebody waits for CI (adr-20261224-a-person-opens-this-macs-ports-to-the-checks). When what does not build stands outside the test's own file, the test is run
  once more with every other changed Go file put back too, helpers included, and that run decides.
- **A path of a document is data.** It is run only when it is the name of a regular file of the tree, and for Go it is never an argument. The
  runners of node, php and shell get it as one word, and never as an option, after its name was checked.
- **What is not proved fails the verification** with a line of the usual form, `risk test: <path>: fail (…)`. The change goes back to the
  stage that writes it, within the two repairs of review; then a person is asked. The author may give a reason under
  `## Tests not seen red first`. The reason goes to a reader, also when it came after the reviews, and into the pull request.
- **A hotfix of any class names the test of its bug**, and one such test has to pass run by itself. It need not have been red.
- **The project's scripts of `ready` run after the tests are proven**, as in Jig, where they are the last gate.
- **After it, the records are asked once more**: no open P0 or P1, the present change read, every stage before with its record, a yes
  to the design. A run that lacks one waits for a person and spends no repair, since no change would bring it.
- **`status: ready` is written into Jig's file only by an autopilot run at the level merge**, whose task Reel closes itself. A run started by hand marks nothing,
  though its task is closed too since adr-20270102-a-merge-closes-the-task-of-a-manual-run-too. If
  the run fails, is cancelled or its pull request is left, the task is taken back to `active`, or it could not start again.
- A run begun before this goes on as it did. T0 and T1 are not asked, nor is a project where Reel runs no checks.

It extends adr-20261224-reel-runs-the-projects-checks-itself, where the only write into Jig's `state` at the end of a run was the
closing after the merge.

## Alternatives

- A stage of its own that writes the tests first — rejected: it changes every route and costs an agent more for each task.
- An agent's own record of the red run — rejected: nothing can check it.
- Putting the run's own tree back and forth — rejected: a daemon that stops in between leaves the change undone.
- Counting any failed check as red, as Jig does — rejected: a test that never ran would be a proof.
- Refusing a test Reel cannot run by itself (a profile it does not run, a line of the map left to CI) — rejected: such a project would
  pass no T2. It is named in the pull request as not proved.
- Warning at T1, as Jig does — rejected: the warning would cost two runs for each test.

## Consequences

- A test helper outside the places above is put back with the code, and one inside them is put back in the second run. A test that needs
  a helper the change adds then fails to build and is taken for red with that note, whatever it asserts.
- Product code in a folder of such a name stays, so its good test passes "without the change", and the author has to give a reason.
- Of a project's script Reel sees only the lines it prints. A line that failed or passed counts for the file that was handed over, whichever
  check of the script it names, as in Jig; a check it skipped, but for its scope, makes the test "not proved".
- `ready` stands in Jig's file until the run ends, also while a change sent back after it is repaired and proven anew.
- Where Reel runs only the project's scripts of a gate and no profile, no test is asked, a hotfix's neither: `ready` says there that the
  records are complete.
- Only the last change report gives reasons, so a repair repeats those that still hold.
- A package is told by the end of its path. A dependency that the change drops, whose last folders are those of a package whose code was put
  back, is therefore taken for the change's own, and a build that misses it counts as red.
- What a risk test writes is written into a copy and is not told as a file the checks changed.
- Where a profile covers the tests of another, it proves the test first, and the other is asked only when nobody did
  (adr-20261224-a-covered-check-runs-once). That may double the runs of a test.
- Each risk test costs two runs, or three, within the 30 minutes of the checks. When they run out the run waits for a person.
- What is red, what stays and what fails the verification is told here for Go and a project's script. For `node`, `php` and `shell`
  adr-20261224-a-test-of-another-stack-is-red-by-its-runners-report says it.
- Jig's gate of the knowledge a change binds is not here: task `port-knowledge-gate`.
- Until Reel runs risk tests in a container, each one of a project checked there is "not proved", a hotfix's bug test too
  (adr-20261225-checks-run-in-the-container-a-person-allowed).
