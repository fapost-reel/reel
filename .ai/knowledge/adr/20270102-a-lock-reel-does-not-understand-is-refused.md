---
id: adr-20270102-a-lock-reel-does-not-understand-is-refused
type: adr
status: proposed
date: 2027-01-02
summary: "Reel reads the lock of npm as data: what it does not understand is refused, a package has the name that was asked for and one sha512, and what the lock claims of archives is looked up when they are unpacked."
domains: []
paths:
  - "domain/packages/**"
---
# Reel reads a lock itself, before any network, and refuses what it does not understand

## Context

Reel is to install the packages of a project itself, in the sandbox and without scripts (the design of REEL-2, approved by the owner on 2027-01-02). npm believes its
lock: with `npm ci` it installed one package under the name of another without a word, since it checks the hash and the version and never the name. A lock is written by
agents and by strangers, and a person has to be able to see what it changes before anything is installed. This record is about the lock of npm; nothing is installed yet.

## Decision

- **`domain/packages` reads the lock, the manifests and `.npmrc` as data of a commit.** It starts no program and asks no network.
- **What it does not know is a refusal, never passed over**: a field npm does not write, a field of another kind, a key that is there twice, two places that differ in case
  alone, a file reached through a symbolic link. A lock whose content cannot be told is an error, which is not the same as a lock without packages.
- **Each package comes from `registry.npmjs.org` under its own name and version, with one sha512**, or is a folder of the project, or is said to come inside the archive of a
  package that passed. An entry marked `hasShrinkwrap` is refused: npm would install what that package's own lock says.
- **What lies in an archive is claimed, not known.** No hash pins such a package, and npm fetches one from the registry where the archive has none. The lock alone cannot
  settle it, and to refuse it would refuse Tailwind 4, so each place is named in `Claimed`, also one the lock does not list. Whoever installs looks for every one of them in
  the archive before the result is used, and refuses where it is not there.
- **A package has the name that is asked for.** An alias is taken only where everyone who asks for it, peers aside, asks for `npm:<that name>`. An alias or an address in
  `overrides` is refused, which is stricter than the approved design: for which requests an override holds is npm's to say.
- **The lock's own words about what may be absent are not believed.** That is counted from who asks for what, and a folder holds the lock only when its record says so of every
  needed package and of no other. What a manifest asks for now has to be what the lock's copy of it says, or the lock does not hold it.
- **Two locks are compared by everything they say** but what only tells about a package, such as its licence. What changed beside the packages is a change too.
- **A foreign address is shown by its host alone**, and of `.npmrc` only names of settings are shown: both may hold a key.

## Alternatives

- Ask npm (`npm ls`, `npm ci --dry-run`) — rejected: it is the program whose trust in the lock is the problem, and it reads the project's settings.
- Fill Go structs from the JSON — rejected: Go takes `Resolved` for `resolved`, npm does not, so one lock would say two things.
- A list of what is forbidden in place of a list of what is known — rejected: each new field of npm would pass until somebody noticed.

## Consequences

- A field a newer npm writes is refused until it is added to the list; projects with private registries, git packages or aliases in `overrides` are refused.
- Without the network it cannot be seen that the lock is silent about a script, or says other dependencies of a package than the package does. Whoever installs looks at what was unpacked.
- A new folder of a workspace that the lock does not know is not noticed: `npm ci` refuses it, and a comparison with an installed folder does not.
- The part of a version 2 lock that npm 6 reads is only compared, not checked: an installation needs npm 7 or newer.
