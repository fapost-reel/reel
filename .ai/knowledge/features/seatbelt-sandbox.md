---
id: feature-seatbelt-sandbox
type: feature
status: active
domains: []
paths:
  - "adapters/sandbox/**"
  - "domain/workspace/**"
  - "spikes/parallel-sandbox/**"
  - "adapters/trees/**"
  - "adapters/secrets/**"
summary: "What confines a node on macOS: the closed list of services (no Keychain), no debugger on others, read-only .git, the mark that finds processes, clean trees, and what a node can still read."
reviewed_at: 2027-01-01
---
# Seatbelt sandbox

## What

`adapters/sandbox/seatbelt` runs every process of a node, `adapters/trees/apfs` gives an autopilot run its tree.
What their ports promise: convention-core-ports. The first experiment is kept in `spikes/parallel-sandbox/`; its
profile is weaker than the adapter's and must not be reused: a node left it through `open`.

## Why

A node writes only where it may, cannot push, and cannot make Reel, macOS or the person do either for it.

## Constraints

- **System services are a way out, so the list of them is closed.** Under the experiment's profile `open` started
  a program with no sandbox at all. The profile now refuses every Mach service but a short list, and `open`, Apple
  events, preferences and launchd jobs by name. A tool that needs another service is answered by adding that one
  service, after asking what it does for its callers. The Keychain (`SecurityServer`, `securityd.xpc`) and `trustd`
  are not on the list: the CLI, Go and git work without them, TLS included.
- **No debugger reaches a process of anybody else, and closing the task port is not enough.**
  `(deny mach-priv-task-port)` stops `task_for_pid`, but a node that signs a program of its own with the debugger
  entitlement (`codesign` works inside, macOS honours an ad-hoc signature) still attached by `ptrace(PT_ATTACHEXC)` to
  any process without the hardened runtime, and killed it. `(deny system-debug)` closes that; a rule on the `ptrace`
  system call does not. Both are allowed again for the node's own sandbox, so a node debugs its own processes.
- **A command gets only the files it names.** The token reaches the CLI on a descriptor of its own; git and Reel's
  other commands never get it, and the agent's commands, which the CLI starts, do not get the token.
- **The whole of `.git` is read-only.** Closing the hooks and the config is not enough: a planted `.git/commondir`
  made git outside run the node's program. So an agent does not commit, and Reel does at ship.
- **Git still runs in a node's tree only inside that node's sandbox.** A repository nested in the tree is the
  node's to write, and git runs the programs its config names.
- **`.ai/config.local.yaml` is closed to reading and writing, `.ai/workspace` and `.reel` to writing**, in both kinds of
  run. The first holds tokens; the others hold what only Jig and a person write.
- **Files that git ignores and that start the person's programs are closed to writing, by their name and everywhere** (`Limits.Sealed`, the list `sealed` in
  `adapters/runtime/claude-code/command.go`): `settings.local.json` of Claude Code, `lefthook-local.*`, `mise.local.toml`, `.envrc.local`, `.envrc.private`. In a
  manual run they are the person's own, run outside the sandbox, and no diff shows that they changed.
  - A rule on the path is not enough: a folder with the file in it is built under another name and moved, or linked, to `.claude`. So no process makes such a file
    anywhere, and a project's test that writes one into a temporary folder is refused under Reel. A template such as `settings.local.json.example` is free.
  - **Packages bring such files too** (`lib0` ships a `.claude/settings.local.json`), and an install that cannot take the old one away fails. So in `node_modules` and
    `vendor` they may be removed, and still not made: a folder made there could be moved. Not in a project that lies below a folder of such a name, where every path
    would match. npm leaves the file out with a warning; on a package with such a file pnpm, yarn 1, go, uv and `unzip`, which composer uses,
    end with an error. A put-back makes a removed one again and
    takes away what the agent made: its `git read-tree` alone runs without the rule and without the person's paths.
  - `.claude/settings.local.json`, where it is there, and husky's `.husky/_`, down to two folders deep, are closed by their path too, where they really lie, so that the
    folder is not moved away and a file that the person linked is not written by its other name. A path that is not there is not named: an agent may make `.claude` a
    link, and the sandbox refuses every command of an attempt that names a file through one. husky sets git's config first, which is closed, so its install gives up
    before it writes there and ends well. The price: a folder that holds one of these places is not moved, renamed or removed whole, nor is one above it (`mv web frontend`
    with `web/.husky`); its files one by one are.
  - Seatbelt folds the case of letters as the disk does, `ſ` for `s` included.
  - The rule on names stands before those of `Hidden` and `Frozen`, and what it allows leaves `.git` out: of rules that match, the last one wins.
  - Reel's own copies of a tree are made without the rule.
  - A file joins the list when git as a rule ignores it and a program runs what it says with no new question. **Not closed**, though git may ignore it, so that no diff
    shows a change:
    - settings of editors and of other agents (`.idea`, `.vscode`, `.cursor`, `.zed`), and `.claude/settings.json`, `.mcp.json` and hooks in a project that ignores them:
      teams share them as well, so git would have to be asked for each project;
    - a folder that is a link: the agent can put a folder of its own in the link's place, so husky's hooks behind a linked `.husky` are not safe;
    - a `.husky` that is deeper, or not there when the attempt begins; `mise.<env>.local.toml` and mise's `config.local.toml`; `.lefthook-local/`;
    - a link that the person made of `.claude/settings.local.json` itself, where it leads to a file that is not there or through another link: the agent can make the one
      or replace the other;
    - the loss of a nested file of a sealed name: its folder can be moved into `vendor`, where it may be removed. No other content can be put there;
    - a second hard link that the person made; a package's own `.claude` moved to the root of a project that has none, whose content the agent does not choose;
    - `.envrc`, which direnv asks about after each change; installed packages and virtual environments, which an install has to write; a file that the project itself
      names and includes.
  - A check in a container does not pass through this sandbox, so what it runs can still write them (adr-20261225-checks-run-in-the-container-a-person-allowed).
- **Processes are found by a mark, not by parent or group.** The profile allows one service name with the attempt's
  id, and `sandbox_check` asks the kernel who is allowed it. A process cannot drop the mark, and it is found after a
  restart of Reel. One that left its session is lost to the process tree.
  - `sandbox_check` is private to macOS and needs cgo. `Check` proves before each attempt that the mark is seen;
    when it is not, nothing starts.
  - The name nobody allows is asked first. In the other order a stranger entering its own sandbox between the
    two questions passes for a node's process and is killed.
  - Two empty looks are not enough: a chain that forks and exits slips between the list and the question. A look
    lists again until no process ended unasked.
  - A command just started has no mark yet, so `Stop` also kills what it started itself.
  - Two attempts with one id stop each other.
- **Reading is closed in home directories, temporary files, volumes and `/dev`**, but for the tree, the state
  directory and the listed places. A listed place must exist and be a real path, or the attempt is refused. A tool installed in the
  home directory is read only as a version a person chose for the project (`Limits.Tools`,
  adr-20261226-a-person-lets-runs-read-one-tool-of-the-home-folder): its folders, or the one file of a PHP of Herd's, are opened, and then names that logins are kept under are closed
  in them again. That ban is a rule of its own after each allowance, because of rules that match the last one wins; it takes the folder as a
  parameter, so it reaches neither the tree nor `Limits.Read`, and it matches the path a file really has, whatever symbolic link led there; a hard link is
  a second real path, which only something outside the sandbox can make. A program alone starts from a
  closed folder too, since `process-exec` is not closed; its libraries and whatever else it reads there are not found. Of `/dev` only the plain devices are open: a node that opened the person's terminal
  would take what is typed there.
- **A conversation gets its terminal by descriptor, and the profile is the same.** Reel opens the pseudo-terminal outside and hands
  it over as input and output (`Command.Terminal`). It is made the controlling terminal before the profile holds, only so that a
  change of the size reaches the agent; `/dev/tty` stays closed even to a command that has one.
- **`/tmp` stays closed, so each tool is told where its temporary files go, by its own variable.** `TMPDIR` is not
  enough: zsh, the shell of a node, names the file of a here-document from `TMPPREFIX` and by default puts it in `/tmp`.
- **Apple's `git`, `clang`, `python3` and `ruby` in `/usr/bin` only look for the real tool**, and remember it in a file of the
  person's temporary folder, which is closed. Without it each start searched again, for 1 to 3 seconds of CPU instead of 0.05. The
  variable `xcrun_db`, not documented by Apple, puts that file into the attempt's own `tmp`. An agent can write there, so the state is emptied
  before each check, and the git that Reel runs itself has a file of its own. A build of Swift asks for five SDKs and six tools, about 10 seconds of each command, more than
  its compiling takes. So Reel asks these questions once for a verification, keeps the file in memory and gives each command a copy; it is never read back from a command that ran code of
  the project, which could name another compiler there. Asked side by side the questions lose answers. A file made under another `HOME` stays valid (both tried on macOS 27, Xcode 27.3). Rejected: opening the person's file, and
  `DEVELOPER_DIR`, which would take the choice of Xcode from the person.
- **Seatbelt filters the network by port, not by name**, so a node reaches only its own proxy, which lets through
  exact host names on port 443. **Of these the agent's own (`Limits.Own`) open for the started process alone** (adr-20261228-only-the-agent-itself-reaches-claude):
  `owner_darwin.go` asks the kernel who holds the other end. Its start time is taken before the process may be reaped, while the pid
  cannot be anybody else's. A copy of a socket between a child's fork and its exec is waited out, for up to 500 ms. A process the kernel is
  silent about is passed over: it is another user's, which nothing in a sandbox becomes, or it has ended.
- **What Homebrew's programs keep is closed** (`/opt/homebrew/var`, `/usr/local/var`: databases, dumps, logs, sites), but for `homebrew` and
  `cache/fontconfig`. The denial stands before the allowances, so a project that lies there is open to its own run. `brew`, `php`, `node`, `psql`,
  `mysql`, `magick` and `fc-list` start without it.
- **A check of an open project reaches this machine's ports** (`Limits.Loopback`,
  adr-20261224-a-person-opens-this-macs-ports-to-the-checks). Its profile denies all but the loopback in one rule, `(deny network*
  (require-not (remote ip "localhost:*")))`, and closes Reel's ports after it. The plain order, `(deny network*)`, an allowance of
  `localhost:*`, then a denial of a port, left some of the denied ports open and closed others, the same ones each time (macOS 27).
  The cause is not known, so **no allowance of connections may stand before a denial that has to hold**; the one of listening does, and the test
  holds it port by port. A command with the
  loopback gets no hosts, whose proxy would be such an allowance. `TestTheLoopbackIsOpenedWithoutReelsPorts` holds it.
- **An agent CLI's own sandbox or permission checks are switched off, and only under this profile.** Codex cannot
  start its sandbox inside another; Claude Code, unable to read `~/.claude`, refuses every write and exits 0.
- **A script after a merge runs under a profile that allows all but the marks** (`(allow default)`, no name of `reel.` but its
  own). Beside `StartDocker` (below) it is the one unconfined start (adr-20261225-a-projects-scripts-run-after-a-merge-once-allowed), of a type of its own made beside the sandbox. `gh`, the Keychain, ssh
  and docker work under it (tried on macOS 27); a program that raises its rights does not: `ps` did not start, and `sudo` is
  expected not to. Nor does a sandbox inside it (`sandbox_apply: Operation not permitted`), because the profile denies
  something: a build that sandboxes itself, as `swift build` or `brew` from source, is expected to fail in a script. What it hands to `open`, `launchctl` or docker carries no mark.
- **A tree is a new repository with the history of the base commit.** A linked worktree keeps its index in the shared
  `.git`; a copy of the folder would bring `.env`, `.ai/config.local.yaml` and the remotes; a clone of all objects
  would bring stashes and other branches. Ignored directories a project needs are carried by name, which
  the team or a profile gives.

- **Docker's client starts with the marks alone** (`StartDocker`): the profile of the scripts after a merge, for one of the fixed
  paths of `docker` and no other program, never one in a home folder. What it runs in a container carries no kernel mark; the
  adapter of the containers marks it with a variable (adr-20261225-checks-run-in-the-container-a-person-allowed).
- **A tree is not always in the data folder.** One of a run checked in a container is moved beside its project, with its record left
  behind (`Trees.Place`).

## Known limits

- **A node can read the environment of the person's other processes** (`kern.procargs2`). No profile rule tried
  closes it. A token exported in a shell, or given to Reel in its environment, is readable by a node. Reel's own token
  is never there. A command of a stage or a conversation reaches no host. The ways that stay are the agent's own talk with Claude, the change it
  leaves, the hosts of a tracker's or a board's server and what checks with open ports reach; the search for secrets knows only known kinds of keys.
- The token sits in the CLI's memory, out of a debugger's reach only because the CLI is signed with the hardened
  runtime. Reel asks for that signature when the CLI first connects, not before the start. One without it is not let out, and stays open to a debugger.
- An agent that replaced its own program by `exec` would still count as the agent: whoever can make it do so runs inside it already.
- `/opt/homebrew/etc`, `/Library` and `/private/etc` can be read.
- `trustd` is closed: a tool that checks certificates through the system's services rather than its own may fail in a
  node. The CLI, Go and git do not.
- An agent cannot listen on a port, so the tests it runs itself that start a server fail. The checks of an open project can, one
  attempt at a time; a server of theirs on every address answers in the local network. Port offsets
  (adr-20261221-macos-only-with-a-launchd-daemon) come with a task of their own.
- Only known ways out are tested. Which one of the overlapping service rules refuses is not shown.
- A partial clone (`--filter`) is refused: a tree is never completed from the network.
- Who reaches the loopback is kept in memory. After a crash of the daemon whose recovery cannot prove that an open check has
  stopped, a new proxy may take a port that check's old profile leaves open, until its processes end.
- A proxy that waits because an open check cannot be stopped tells nobody that it waits.
- **An agent's own `swift build` fails in a node** (Swift 6.4.4, macOS 27); Reel's checks do not. In any sandbox Foundation writes a file "atomically" through the person's temporary folder
  (`/private/var/folders/…/T/TemporaryItems/NSIRD_*`), which is closed and which `TMPDIR` does not move. `DIRHELPER_USER_DIR_SUFFIX` does: libc adds it to that folder, `..` included, for every
  program that asks for it. So it can lead into the state directory, whose folder has to exist before; one that libc makes in `T` itself cannot be deleted. Swift's build system
  starts the compilers, the linker and `dsymutil` with an environment of their own, where the variable is lost, so the checks give it a toolchain whose every tool is a wrapper (`SWIFT_EXEC`, `CC`), and clang may write no index (`--disable-index-store`). `xcrun` has `xcrun_db` for its cache. SwiftPM's own sandbox is turned off by `--disable-sandbox`.
  Any program that writes so needs the same. All of it is the script in `domain/verify/swift.go`.
- **Gradle does not start in a closed node** (tried with 8.2 under the same rule for the network): it opens a port of this machine for its locks and its daemon. With the ports open it builds, and then lacks every
  package, which lies in `~/.gradle`. Maven keeps packages and its own plugins in `~/.m2`.
- **Java takes the home folder from the system and not from `HOME`** (tried with JDK 11), and its temporary folder not from `TMPDIR`.
- Dart keeps packages in `~/.pub-cache` by absolute paths, and Flutter writes into the folder of its SDK. .NET keeps them in `~/.nuget`, and its tests talk over TCP. Read in their sources, not tried.
- Without the ports a unix socket is closed too.
- `/dev/ptmx` is closed, so a tool that opens a pseudo-terminal fails in a node.
- A sandbox does not start inside another, so Reel's own tests of it are refused in a node.
- Each tree holds its own pack of the whole history. The price on a large repository is not measured.
- Submodules and Git LFS files are pointers in a tree.
- A manual run refuses a checkout with any change, a file ignored only by the person's global gitignore included, such as Claude Code's
  `.claude/settings.local.json`. The refusal names the files and the way out, `.git/info/exclude` or `.gitignore`, which the start, the
  snapshots and the clean-up all read. Passing such a file over at the start alone is no way: each snapshot of the run
  would take it into the change, which is sent and then taken back out of the folder. To pass it over, a run has to keep which files lay
  there at its start, and with what content: by the person's patterns alone a file the agent wrote would be hidden too, and that one of Claude Code can name programs.
  The way out has the same price, as in any project that ignores such a file: what an agent writes into it in the person's checkout is in no change. The sandbox closes
  only the few names above. So it is a person's choice, named and not made by Reel.
- pnpm warns, and yarn 1 and composer stop, when the home folder is closed. Reel's own checks give them an empty one; an agent's
  command and a project's script do not get it.

## Decisions and rejected alternatives

What a node may touch and why: adr-20261222-a-node-runs-on-a-token-of-its-own, which superseded adr-20261222-what-a-node-may-touch.
