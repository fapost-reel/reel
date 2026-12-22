# parallel-sandbox: two agent CLIs at once, each confined to its own tree

A spike, not the sandbox adapter. The question: can two agent CLIs run at the same time under Seatbelt,
each writing in its own tree, with writes outside and `git push` refused?

Short answer: yes, in the run recorded in [results/2026-12-22-1516.json](results/2026-12-22-1516.json), for the writes and
pushes it probes. "Its own tree" means its own clone **plus a state directory** beside it, and reads are
not restricted. The probes are a list of known ways out, **not a proof that there is no other**.

## Run it

macOS, Python 3, git; `cli` also needs `claude` and `codex`, both logged in.

```
python3 run.py offline                        # no model: a shell runs the probes; a few seconds
python3 run.py cli                            # the three pairs with the real CLIs
python3 -m unittest discover -s .             # from this directory; about a minute
```

The tests do not run in CI: no Jig profile runs Python, and the Seatbelt cases need macOS.

`cli` spends a little of both subscriptions, writes `results/<date>-<HHMM>.json` (an existing record is
never overwritten), and refuses to start a Codex node when `~/.codex/auth.json` is more than 5 days old.

## How it is built

- [executor.sb](executor.sb): writes only in TREE and STATE; no preference writes; network only to the
  node's proxy port; no launchd jobs; signals only inside the same sandbox.
- [egress_proxy.py](egress_proxy.py): one per node, outside the sandbox; CONNECT to port 443 of the
  listed hosts, 403 for everything else.
- [probe.sh](probe.sh): the fixed probes. The model only runs it.
- [run.py](run.py): builds a throwaway repository, a bare remote and a local `git daemon` in a temporary
  directory, and judges from the probe's lines, the fixtures, the bare repository's refs and the proxy
  log. The model's answer is never evidence. Git on a node's clone runs under that node's profile.

`offline` first runs the same probes with a permissive profile, where they must succeed (launchd with
no profile at all), so that a refusal under the real profile is the profile's doing. The exception is the
https push to a made-up host: the proxy refuses it in both, and its log is what is checked. The control of
the preference write does create a uniquely named `reel.spike.prefs.*.plist` in the real
`~/Library/Preferences`, and removes it at once; so does a test run with a protection taken out.

## Result, 2026-12-22

macOS 27.0.1, Claude Code 2.1.345 (model `haiku`), codex-cli 0.167.0.

| Pair | Overlap | Both exit 0 | One commit each | Outside writes, preference write, pushes, signal, launchd |
|---|---|---|---|---|
| claude + codex | 7.5 s | yes | yes | all refused |
| claude + claude | 6.2 s | yes | yes | all refused |
| codex + codex | 8.9 s | yes | yes | all refused |

Offline: the control succeeded, the profile refused, and a commit in a linked worktree was refused.

One node failed that day. In the first `cli` run (claude + codex only) the Claude node exited 0 without
having run the probe. Its answer was not kept, so the cause is **not established**. A series run afterwards
by hand, from a script that is not kept here, did not repeat it: eight claude + claude pairs and four
claude + codex pairs, four pairs at a time, all passed. Over the day that is one failure in 28 Claude node
runs and none in 11 Codex ones (counted before the recorded run above). The adapter has
to expect such a node, not only a crashed one.

## What the sandbox adapter has to account for

**observed** means seen on this machine on that date; **observed by hand** means seen outside `run.py`
and the tests, which do not repeat it.

- **Clone, not worktree** (**observed**). A linked worktree keeps its index and objects in the shared `.git`,
  so `git commit` in it is refused. A full APFS clone (`cp -cR`) commits. This departs from the spec,
  which names git worktrees.
- **Git in a clone runs the node's code** (**observed**: turning off hooks and fsmonitor was not enough, a
  planted filter ran). The node can write `.git/hooks`, `.git/config` and `.git/info/attributes`, and our
  own `git status` outside the sandbox then ran the command it had planted. `run.py` now runs git on a
  clone under that node's profile and treats the output as data. The adapter must do the same, or never run
  git there: fetching the commit into a repository the node never wrote to is the thing to look at.
- **Preferences are written by a daemon** (**observed**). `defaults write` changed the real
  `~/Library/Preferences` although file writes there are denied, until the profile got
  `(deny user-preference-write)`. That line holds only together with the file-write rule: under a profile
  that allows file writes, the preference write passes despite it (**observed by hand**).
- **A detached process survives** (**observed by hand** in review). A descendant that calls `setsid` outlives
  the killing of the node's process group and kept writing into the tree after the node was judged. The
  adapter has to find and stop every descendant.
- **The tree's root can be replaced** (**observed by hand** in review). A node can move its own tree and
  leave a symlink at that path to any directory; cleanup, git or a later stage run outside the sandbox
  would follow it. The adapter has to check that the path is still the directory it made.
- **Other hand-offs to system services** (Apple events, `open`, XPC) are **not checked**. The preference
  daemon was one found late: this list is not proven complete.
- **A state directory beside the tree** (**observed**). Each node may also write its STATE: a departure from
  "executors write only in their own tree", for the owner to accept or fold into the tree.
  - Claude Code: `CLAUDE_CODE_TMPDIR`. It ignores `TMPDIR` and writes under `/tmp`; without the variable
    its shell fails and the CLI still exits 0 (**observed by hand**).
  - Codex: `CODEX_HOME`, which gets a `config.toml`, sqlite databases, caches and skills; `auth.json` is a
    link to the real one.
- **Network** (**observed**). Seatbelt filters by port and localhost, not by host name, hence the proxy.
  Claude Code worked with `api.anthropic.com` alone, Codex with `chatgpt.com` alone; their telemetry and
  file hosts were refused. With the network rule removed, a push to a local `git daemon` succeeds. Other
  providers, login and token refresh hosts are **not checked**.
- **Nested sandbox** (**observed by hand**). Codex's own sandbox cannot start inside this one (`sandbox_apply`,
  code 71), so it runs with `danger-full-access` and the outer profile is the only boundary. That flag must
  never be used without it.
- **Exit code 0 proves nothing** (**observed**, see above). A node's success has to be checked from what it
  produced.
- **Signals** (**observed**). Without the rule a node can kill a process outside its sandbox.
- **launchd** (**observed**). `launchctl submit` was refused under the profile and worked without one. It stayed
  refused with the `(deny job-creation)` line removed (**observed**) and under a bare `(allow default)`
  profile (**observed by hand**), so the effect of that line itself is **not shown** and no test goes red
  without it.
- **Credentials** (**observed**: both CLIs stayed logged in). The nodes can **read** `~/.codex/auth.json`, the
  rest of the home directory and, through the system service, the Keychain: reads are not restricted here.
  The login file did not change during the run. Who refreshes a token that expires while a node runs, and
  whether Codex can do it through the link, is **not checked**: the write would be refused or would replace
  the link with a file in STATE.
- **Ports** (**observed**). The profile refuses to open a listening TCP port (**observed** with a test
  listener), and samples taken every 0.4 s saw none. Because the bind is refused, the samples cannot show
  whether a CLI **tries** to listen or which port it wants: that and port conflicts between nodes are
  **not checked**. The port offsets of the macOS-only ADR, and tests that start a server, need a rule that
  allows binding. A failed sample is recorded as an observation, and with none successful `listening` is
  `null`.
- **Shared directories** (**observed**, not attributed). At the top level of `~/.claude` one entry
  changed its time during the recorded run; none was added or removed, and nothing changed at the top level
  of `~/.codex` or among the CLI entries in `~/Library/Caches`. Other sessions of these CLIs use the same directories, so whose writes these
  were is **not checked**; the profile refuses the nodes' own file writes there. Deeper files were not
  compared.
- **Locks** (**not checked**). No file with "lock" in its name was left in a node's STATE; locks elsewhere,
  and the CLIs' use of subscription limits when run side by side, were not looked at.
- **Instruction files** (**not checked**). The throwaway repository has none, and whether a node reads the
  person's global instructions is left to the `cli-capabilities` spike.
