---
id: adr-20270101-without-stops-a-sending-is-made-again-once-the-forge-shows-what-arrived
type: adr
status: accepted
date: 2027-01-01
domains: []
paths:
  - "domain/nodes/**"
  - "domain/lead/**"
  - "adapters/runtime/ship/**"
  - "adapters/forge/**"
summary: Without stops Reel sends again by itself once a whole answer of the forge shows what arrived, at most three times and ten looks, then tells the person once; the first attempt Reel broke off is forgiven, later ones repeat while attempts last.
---
# Without stops a sending is made again once the forge shows what arrived of it, and a break-off of Reel's is no fault of the task

## Context

A network that was down for a moment while Reel pushed, or an answer of the forge that was lost, held the finished work until a person pressed "Repeat", also
without stops. So did the second restart of Reel during one stage. A push or a pull request cannot be taken back, so until now nothing that acts outside was
ever repeated by Reel.

The owner said on 2027-01-01: "на автопилоте без подтверждения рил должен все делать сам" (on the autopilot without confirmations Reel has to do everything
itself). The coordinator allowed the repeat of a sending of unknown outcome on their behalf, with the conditions below; the owner has not read it.
In Jig the agent looks at the branch and the pull request and sends again by itself.

## Decision

Only without stops. A run with stops, a manual one and a project that is not without stops now behave as before.

**A sending** is repeated when all of this holds:

- **It is over for certain**: it failed for the network, a limit of time or of the provider or a stop of Reel, or its end is unknown and the runtime itself came back
  (`attempt.returned`), so that no git of it goes on. That the sandbox finds no process (`attempt.gone`) is not enough,
  but asked too: a script of the project may outlive the sending. One that the person stopped is theirs.
- **The forge has shown what arrived**, at a look taken a while after it. Either nothing of it is there, no branch and no pull request, and no branch of that name was ever seen there, whosever it was;
  or the branch holds the very commit of the run, with its open pull request or with none. Only a whole answer that succeeded says "none": an error, a refusal, an
  empty answer or a part of a list is silence, and silence proves nothing. At the level commit, where nothing goes to the forge, the same is asked of the branch in the person's repository.
- **Nothing a person said stands against it**, asked again in the write that repeats it: trust, the level, a pause, a cancel, a later run of the task, files of git that changed.
- It is the ordinary sending: it finds what is there, pushes nothing twice, opens no second pull request and forces nothing.

**The looks end.** One stop is looked at after 1, 3, 7, 15… minutes, ten times at most, some 17 hours, counted anew after a restart of Reel; a run is sent again three times at most since a person's last word. An answer that
only a person can settle, somebody else's commit, a branch that was taken away or a pull request that is merged or closed, ends them at once. The queue goes on meanwhile.

**That a look saw the branch stands in the journal** (`sending.seen`): a push whose answer was lost records nothing, and a branch deleted later would else be made anew.

**The person is told once**: nothing while Reel still tries, and one message when the sending is theirs, `sending.left` or the last stop. It is theirs too once they take the autopilot back.

**A refused access at ship goes with the suspension of the project**: its try is a look first, then the sending.

**A stage in its own tree**: the first attempt of a node that Reel itself may have broken off is not one of its attempts. Every other one of unknown outcome is repeated while there are
attempts, no longer once. With none left the run is closed, or goes on without the check of a plan, as after any failure, and only where the tree is as the attempt found it; where it is not, the run waits, since closing would lose the unfinished change.

It replaces, for the mode without stops alone:

- of adr-20261222-reel-ships-the-work-itself, "Ship never repeats itself";
- of adr-20270101-without-stops-a-limit-and-a-suspension-pass-by-themselves, "A stage that acts outside is never repeated by itself", and that a refusal there is a person's to lift;
- of adr-20261222-a-project-autopilot-has-two-modes, that an unknown outcome is repeated once, that a stage that acts outside is never repeated by itself, and that the repeat takes an
  ordinary attempt;
- of adr-20261225-checks-run-in-the-container-a-person-allowed, that a verification of unknown outcome may be repeated once.

## Alternatives

- Repeating a sending at once, since the commit has fixed dates — rejected: a push still under way, or a branch somebody deleted, would not be seen.
- Repeating a sending that Reel's own death cut — rejected: its git may still push, and nothing proves that it does not. The page says what to check and what to press.
- Taking "nothing was sent" in the words of a failure for the proof — rejected: it rests on words.
- Keeping what a look saw in memory — rejected: a restart would forget it.
- A migration for the new events — left out, as for the limit and the suspension: an older build writes over none of them, and one would close the way back.

## Consequences

- While Reel still looks, the page shows the run among what waits for the person, and a press of theirs is as good as before.
- A run that resolves a conflict is not sent again by itself: its branch holds the commit before, which the look cannot tell from somebody else's.
- Where the person takes the autopilot back and Reel restarts before its next look, within half a minute, no message comes; the page shows the run.
- A forge that is silent for longer than the looks last leaves the sending to the person.
- An access that stays refused over ten looks keeps the project suspended until a person lifts that.
- The repeat was tried with git and a forge of the tests, not against GitHub or GitLab.
