---
id: adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder
type: adr
status: proposed
date: 2026-12-26
domains: []
paths:
  - "adapters/hometools/**"
  - domain/workspace/hometools.go
  - domain/nodes/hometools.go
  - domain/lead/hometools.go
  - "adapters/sandbox/**"
  - adapters/runtime/claude-code/execution.go
summary: A person chooses, for each project, one version of Node (nvm), of Python (pyenv) and of PHP (Laravel Herd, one file) in their home folder that its runs may read; nothing by default, names that hold logins stay closed, no link is followed, no repository or agent can grant it.
---
# A person lets a project's runs read one version of a tool in their home folder

## Context

The sandbox closes the home folder, where the keys and logins of a person lie. Version managers keep Node and Python there too, so the
runs of a project that needs such a version found another one or none. adr-20261222-a-node-runs-on-a-token-of-its-own says that a tool in
the home directory needs an entry in the list of what is read. Who writes that entry, and how wide it is, was open. Approved by the agent
of an unattended run (`tools-in-the-home-folder`), not by the owner; proposed until the owner accepts it.

## Decision

- **Nothing is read until a person chooses.** `home_tools` is a person's setting of one project, empty by default, kept in Reel's database
  and its journal. An agent is refused, and no file of a repository is asked: `.nvmrc` neither grants a version nor picks one.
- **What is chosen is a name, never a path**: one exact version of a manager from a closed list in code (`nvm` for Node, `pyenv` for
  Python, `herd` for the PHP of Laravel Herd). Where its versions lie is in that list.
- **Only the folders `bin`, `lib`, `libexec`, `include` and `share` of that version are opened**, for reading. Its `etc`, where npm keeps a
  configuration for every user, the manager's folder and other versions stay closed, and nothing there is written.
- **A version of Herd's is one file, and that file alone is opened.** Herd keeps each PHP as `phpNN` in one `bin`, beside composer, a mail
  server and coding tools, so its folder is not a version's. Only a name of that form can be chosen, and only a regular file that can be run.
  A run finds it as `php`, by a link in a folder of its own state directory: Herd's own link `php` leads to whichever version is current.
- **In what is opened, names that logins are kept under are closed again**, `.npmrc`, `.netrc`, `.env` and `.ssh` among them: people and
  tools leave them in odd places, and the kernel holds the ban for files that come later too.
- **A link is never followed.** Every folder from the home folder down has to be a real one, asked when it is chosen and again by each
  attempt. A link within the version that leads out opens nothing, since the kernel judges a file by its real path.
  A hard link is a real path of its own: one to a key would be read, but a node can make none there.
- **All that is run for the project gets it**: agents, conversations, checks, risk tests and the scripts of the gates. Its `bin` stands
  first on their `PATH`. Reel's recovery, the reading of an issue and containers do not.
- **A chosen version that is not there starts no run**, and an attempt is refused rather than given another version.
- **While a tool is chosen no green result is carried**: a package installed into the version changes what the checks run, and no key sees it.
- **It works in next as in stable.** The records are apart, so a yes in one is none in the other.

It extends, and leaves standing:

- adr-20261222-a-node-runs-on-a-token-of-its-own: this is how an entry for a tool of the home directory comes about;
- adr-20261224-reel-runs-the-projects-checks-itself: an environment made on a Python of the chosen version of pyenv runs, too;
- adr-20261224-a-green-result-is-carried-over-documents: nothing is carried while a tool is chosen.

## Alternatives

- The manager's whole folder — rejected: wider than the need, and it opens versions nobody chose.
- A path a person types — rejected: a slip opens the home folder.
- Jig's `run.path`, a folder put first on the `PATH` — rejected as the path a person types; what it was made for, Herd's PHP, is a choice here.
- Taking Herd's PHP because the project is one of its sites, as Jig does — rejected: no file, of the project or of Herd, opens anything.
- Herd's whole `bin` — rejected: it opens programs nobody chose, and its `php` changes with `herd use`.
- The version `.nvmrc` names, among all installed — rejected: a task could then choose what is opened, though only among tools.
- Copying a version into Reel's data — rejected for now: hundreds of megabytes each, a Python that knows its own path, and copies that age.
- Refusing a version in which a login is found — rejected: tens of thousands of files to walk at each attempt, and one may come later.
- Rust, Maven and Gradle now — rejected: without `~/.cargo`, `~/.m2` and `~/.gradle` they are of little use, and there the packages lie beside
  logins. Reel runs no checks of Java yet.
- Giving it to the checks alone — rejected: an agent that cannot run the tests it writes finds out a stage later.

## Consequences

- Whoever asks the sandbox which version of a program a project finds has to ask with the tools chosen for that project, or a project is
  refused for want of the very Node it was allowed.
- Agents read the packages a person installed globally into the version, private ones too, and could send them to the model.
- A login under a name that is not in the list, or in the text of a package, is read. The list is code: a new name is a change of it.
- Herd's `php.ini` is not read, so its settings, such as the limit of memory, do not hold in a run; nor is its Composer: `composer validate` needs
  one of Homebrew's. Herd was not there to try this on: its layout is from its documentation, and the tests use a stand-in.
- After a version is removed or replaced by a newer one the person chooses again, for each project.
- A conversation that is open and a stage under way keep what they began with after the choice is taken back.
- `NVM_DIR` and `PYENV_ROOT` in other places, fnm, volta, asdf, mise, rbenv and SDKMAN are not found. A manager is added as a line only when
  its versions stand alone, with no login beside them inside one, and with a migration, even an empty one, so that an older Reel refuses the record.
- A package linked into a version from the person's own folder (`npm link`, an editable install) is not read.
