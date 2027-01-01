# What Reel takes from others

Reel is under the [MIT licence](LICENSE). These parts are other people's work, under licences of their own.

## In this repository

| Part | Where | Licence |
|---|---|---|
| [Jig](https://github.com/fapost-jig/jig), which Reel is developed with | the files [.ai/manifest](.ai/manifest) lists: scripts, templates, profiles, and the skills, agents and hooks in `.claude/` and `.codex/` | MIT, Copyright (c) 2026 Alexander Zinchenko; the text is that of [LICENSE](LICENSE) |
| Ideas, rules and wording taken over from Jig | instructions of the stages in `domain/process/defaults/`, messages in `domain/notices/`, cases of the tests | MIT, as above |
| Knowledge and specifications of Jig, as fixtures of the tests | `domain/jigformat/testdata/` | MIT, [LICENSE-jig](domain/jigformat/testdata/LICENSE-jig) |
| Jig 1.7.0 as installed, which the tests run; its `jig.mjs` holds code of yaml (ISC, Copyright Eemeli Aro) and zod (MIT, Copyright (c) 2025 Colin McDonnell) | `domain/jigformat/jigtest/testdata/` | MIT, [LICENSE](domain/jigformat/jigtest/testdata/LICENSE); [LICENSE-yaml](domain/jigformat/jigtest/testdata/LICENSE-yaml), [LICENSE-zod](domain/jigformat/jigtest/testdata/LICENSE-zod) |

## In the program you build

`make build` downloads these packages and puts them into `bin/reel`. The ones Reel names itself:

| Package | Licence |
|---|---|
| Go's own library and runtime | BSD-3-Clause |
| go.laravel.com, github.com/creack/pty | MIT |
| github.com/coder/websocket | ISC |
| golang.org/x/sys, golang.org/x/term, golang.org/x/text | BSD-3-Clause |
| go.yaml.in/yaml/v4 | Apache-2.0 and MIT, with a NOTICE |
| vue, @inertiajs/vue3, laravel-echo, @laravel/echo-vue, pusher-js, @xterm/xterm, @xterm/addon-fit | MIT |
| @fontsource-variable/roboto-condensed, @fontsource-variable/roboto-mono (the fonts) | OFL-1.1 |

Each brings packages of its own; SQLite, in the public domain, comes with modernc.org/sqlite. [go.mod](go.mod) and
[package-lock.json](adapters/delivery/laravel/package-lock.json) name them all, with versions. On 2026-12-26 every one that
reaches the program was under MIT, ISC, BSD-2-Clause, BSD-3-Clause, Apache-2.0, OFL-1.1 or the Unlicense; none asks for
Reel's own code in return.

Whoever hands on a built `reel` hands on the full texts of these licences and the NOTICE files with it.
