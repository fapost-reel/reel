---
id: adr-20261224-a-test-of-another-stack-is-red-by-its-runners-report
type: adr
status: accepted
date: 2026-12-24
domains: []
paths:
  - "domain/verify/**"
  - "adapters/runtime/claude-code/**"
summary: Reel takes a risk test of jest, vitest, PHPUnit, Pest or tests/run.sh for red only by an assertion in the runner's own report; at any doubt the test is not proved, which fails nothing.
reviewed_at: 2026-12-24
---
# A test of node, php or shell is red by an assertion in its runner's report

## Context

Reel sees a risk test of Go fail without the change (adr-20261224-reel-sees-a-risk-test-fail-without-the-change). For the other
stacks it said "not proved": a test that fails and a set-up that is broken look alike in what their runners print. Jig takes any
failed check for red there. In a language that is not compiled, code that is put back breaks a test in many ways that say nothing of
what the test asserts.

## Decision

- **The runner's own report for programs is read, never what was printed**: the JSON of jest and vitest, the JUnit file of PHPUnit and Pest
  (also through `php artisan test`), and the rows `tests/run.sh` writes where `JIG_TEST_REPORT` names. The runner is started by Reel on
  the one file, and only results of that file count.
- **Red is an assertion of the test**, with an exit code and a report that agree. An error that is no assertion, an assertion that wraps such
  an error or speaks of one that is thrown, and a text that shows a missing module, class, command, file, key or service, or an answer 500, are
  doubtful: code that is not there throws too.
- **What stays in the copy beside the test makes a red doubtful when the change edits it**: manifests and lock files of packages, set-up files
  of the runner, `__mocks__`, `__fixtures__` and `__snapshots__` beside the folders kept for Go. A raised package or a changed helper may not fit
  the code before the change. Data, snapshots and other tests do not count.
  These files stay for a test a project's own script runs too; its red is still the script's line.
- **Doubt is "not proved"**, a line with the reason that fails nothing and goes into the pull request. So are a file that did not load, no test, all tests
  skipped, no report, an unknown status, and a run over its 3 minutes. A refusal of the sandbox is `blocked` and a killed test
  `incomplete`, as for Go.
- With the change, an assertion that fails fails the verification; any other failure is "not proved". A test that passes without the change
  too fails it, as for Go.
- The stage's mark `Proves` says so: a run begun before goes on as it did. Nothing changes for Go.

## Alternatives

- Reading the text of the runners — rejected: a test writes to the same output.
- Taking an import that misses a file the change adds for red, as a build of Go — rejected for now: nothing tells for certain that it is not another
  part of the set-up that is missing. A test of new code is therefore "not proved" here.
- A second run with the helpers put back too, as for Go — rejected: without a compiler nothing says that it was the helper that broke.
- Failing the verification at a doubt, as for Go — rejected: these projects passed before, and no repair mends a set-up.

## Consequences

- The report is written in the process of the test and with its rights. A test that means to forge it can, as one of Go can print a verdict.
- `tests/run.sh` has no message in its report. Reel looks in the output for signs of an absent set-up, and a test that hides its errors
  (`2>/dev/null`) shows none and counts as red. A `tests/run.sh` that writes no report is "not proved".
- Only what a failure says is seen. A test that swallows an error itself and then compares a value counts as red.
- A test of the kind "throws an error" is "not proved" whenever its failure is about the error.
- A change that raises a package or edits a shared helper has its tests "not proved", also good ones.
- vitest 1 writes no name of an error into its report, so its failures are "not proved". A case PHPUnit inherits from another file is too.
- Built output that git ignores, such as `dist`, is not put back: a test that loads it passes without the change and needs a reason under
  `## Tests not seen red first`.
- The bug test of a hotfix that is "not proved" stops nothing, as before; the pull request says so.
- The formats come from the runners' sources and their documentation. Reel's tests use stubs: it was not tried on the real programs.
