---
id: adr-20270101-without-stops-reel-merges-what-it-could-not-check-and-writes-it-down
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/lead/**"
  - "domain/nodes/**"
  - "domain/verify/**"
  - "adapters/delivery/laravel/handlers/runs/**"
summary: Without stops Reel merges on a green CI what the sandbox or the project kept it from checking, after a record that names it; refusals stay, a raised version is still asked about, and a run that waits for a person keeps no place.
reviewed_at: 2027-01-01
---
# Without stops Reel merges what it could not check itself, and writes it down

## Context

The autopilot without stops still waited for a person's press before many merges. A change of `cmd/reel` waited every time: its
tests do not run in Reel's sandbox, and 14 of them start a sandbox of their own, which no right would mend. A project without checks that Reel runs waited
after every task, and the one that was asked about kept its place, so the queue stood.

The owner said on 2027-01-01: "на автопилоте без подтверждения рил должен все делать сам" (on the autopilot without confirmations Reel has to do everything
itself). Asked whether Reel may merge work whose criterion could not be proven here, and work of a project without checks Reel runs, with a record of what was
not checked, they answered: "Да, разрешаю, пусть сливает сам с записью" (yes, I allow it, let it merge by itself with a record). The coordinator
approved the design on their behalf; the owner has not read it.

## Decision

Only for a run in the mode without stops (`free`), but where a point says otherwise. A run with stops and a manual one ask as they did.

- **It merges by itself once the checks of the pull request have passed**, also where the sandbox refused a check, where Reel ran none of the project's checks,
  or does not run one of its profiles. At least one check has to have passed on the very commit that is merged, and none failed: where none runs, the pull request is left open with that reason.
- **What is refused stays refused**: a red check, an open P0 or P1, a commit of somebody else's in the branch, a secret, a conflict nobody reviewed, a named check that did not pass. A
  refusal is no confirmation.
- **What did not run here is written down before the merge**, as the record `merge.unchecked`: who decided, the autopilot or, for a raised version, the person, the commit, and each thing with a reason of its own from a fixed list: the names left to CI, what Reel did not run of its own, and the tests built for macOS alone in the
  packages that were left. Without the record nothing is merged. The pull request and the page of the run say the same.
- **Reel never says that CI ran them, or that it did not.** It does not know on which system CI runs. A test that skips itself on Linux is not seen, a line names at most 30
  packages and counts the rest, and a full set that `verify.full_run: ci` leaves to CI is merged without a record, as before.
- **A raised version, or one that cannot be read, is asked about in every mode.** A release cannot be taken back.
- **A clean review is** no open P0 or P1, and every review the route has passed. T0 and T1 have none, and get none for this.
- **A run that waits for a person keeps no place from the next task.** That is one about whose merge a person is asked, and one that was answered and cannot go on, as when its base cannot be had. For
  the second the switch of the project decides and not the mode the run began with, since it is the next task that waits. Once it can go on it goes first again, and one held by a hotfix never lost its turn. A
  pull request that waits for its checks still keeps one, but for a look of Reel's own at one it had left
  (adr-20270101-without-stops-reel-looks-again-at-a-pull-request-it-left).
- **A question asked before this is taken back** (`pull.unasked`) where nobody would be asked now, and the wait for the checks counts anew.
- **"Leave open" pressed while Reel looks at the pull request holds**: the end of the wait is read once more right before the merge.
- A project that is without stops already stays so; the settings say what it means.
- **A criterion that could not be proven here goes on too, where what would prove it is a check whose program is missing here.** Its row `unproven` ends with the name of that check, and Reel gives the names
  (`could not run here: …`) where the shell looked for the program and found none, in the place and with the rights the checks run with. A program that is there and fails, or a question it did not answer, is no such
  proof, and no name of a file or a package can write that line. Nothing else confirms that a criterion cannot be proven here. What the sandbox refused is left to CI as before, but a criterion that rests on it waits for the person: a real
  fault may stand beside the refusal. Nor does a profile Reel does not run, for the agent can run its checks. The reason the agent writes beside the name counts for nothing.
- **Which of those checks would prove the criterion is the agent's word**, as the proof of a row `proven` is. So the criterion, in the words of the task's documents, and the name stand side by side in `checks.unproven`, the
  record of the merge, the pull request and on the page of the run. A run that resolves a conflict names it in its commit there, since the text of the request is of the run before.
- **A row without such a name is taken for one nobody tried**: the verification is sent back while it has attempts, and the last one stands as written and waits for the person. So does a run whose later attempt ended another way. No repair is spent, since nothing of the change is at fault.
- **A criterion that was checked and does not hold is never merged**, nor is one beside it: `broken` and a red check are as they were.
- **The mode is asked once more right before the work is sent.** A run that is not without stops any more, or whose level opens no pull request, waits at its verification again.

It replaces, for a run without stops alone:

- "A new task waits for the merge of the one before", which the owner decided on 2026-12-23
  (adr-20261223-an-autopilot-run-starts-from-a-copy-of-main-that-reel-keeps): since 2027-01-01 not for one that waits for a person;
- of adr-20261226-work-reel-did-not-check-waits-for-a-person, that such work waits for a yes, and that the run keeps its place meanwhile;
- of adr-20261224-a-person-opens-this-macs-ports-to-the-checks, "Nothing that was left is merged unasked";
- of adr-20261223-a-raised-version-waits-for-a-person, that the run keeps its place while a person is asked;
- of adr-20261222-a-project-autopilot-has-two-modes, that an answered run gets the next slot before a new task: not one that cannot go on;
- of adr-20261223-the-teams-settings-stand-in-jigs-file-and-a-persons-own-in-reel, that a pull request that waits to be merged takes a place of its project: not
  one whose merge a person is asked about;
- of adr-20261222-reel-ships-the-work-itself, that the owner rejected sending unverified work with a mark on it: taken back on 2027-01-01;
- of adr-20261226-what-cannot-be-proven-here-is-no-fault, that a row `unproven` waits for a person at once in every mode and nothing of the run is sent, and of
  adr-20261230-a-pull-request-carries-a-short-summary-and-the-proof-stays-in-reel, that such work is not sent at all: both for a row with a name Reel gives.

## Alternatives

- Opening more of the sandbox — rejected: a sandbox does not start in another, so those tests would fail all the same.
- `make mac` as a script after the merge — rejected: a person allows the text of the script, and it would run fresh code of an agent outside the sandbox.
- A setting "merge what was not checked" — rejected: the mode without stops is that answer.
- Telling the system of CI by the name of a check — rejected: the record would claim what Reel does not know.
- Taking the agent's reason why a criterion cannot be proven here — rejected by the owner: it may not have tried.
- A refusal of the sandbox as a confirmation, told from a fault by what `go test` printed — built and taken out, 2027-01-01: four reviews in a row found one more output in which a real fault was taken for a
  refusal, the last a `go test` started by a test. The plan shown to the owner named this outcome and its price, that tasks which change the command `reel` wait for them; they answered
  "Веди 95" (lead 95 on), 2027-01-01. Reading the events of `go test -json` instead was not tried.
- Binding a criterion to its test by the documents of the task — rejected for now: only a risk names its test, a criterion does not.
- Closing a run whose criterion nobody tried to prove — rejected: the person could no longer accept it by a press.
- Closing every run that waits — rejected: its work could not be sent back for a repair.
- The autopilot giving the person's yes itself — rejected: that decision is the person's word, and the page and the yes to sending read it so.

## Consequences

- A fault that only a test for macOS shows can reach the default branch. The record names the tests; `make mac` or `make stable` finds it later.
- A change of `cmd/reel`, whose tests the sandbox refuses, still waits for the person when a criterion rests on them, unless a row `ci` names its check.
- A program that lies only in the person's home folder, and that they have not let the runs read, counts as missing: neither the checks nor the agent can run it here.
- The name of a check whose program is missing can be given for a criterion it does not prove. The record shows the pair, and nothing stops the merge. `ci`, which names the check that has to pass, is the stronger
  row, and the form asks for it first.
- A criterion that no test proves and no program lacks, such as a look at a real phone, costs one more attempt of the verification and then waits for the person.
- The safety of such a merge is that of the project's CI. A change of the CI itself weakens it.
- The next task may start without the work that waits for a word, and conflict with it later.
