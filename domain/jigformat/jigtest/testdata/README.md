# The copy of Jig that the tests run

`jig/` is Jig 1.7.0 as it was installed in this repository: every file its `.ai/manifest` lists, the
manifest, and `.claude/settings.json` and `.codex/hooks.json`, which hold its hooks. The folders `ai/`,
`claude/` and `codex/` are `.ai/`, `.claude/` and `.codex/` of a project: under those names Claude Code and
Codex would take the skills in them for this repository's. `agents-section.md` is Jig's part of `AGENTS.md`
between lines of a project's own. Upstream: <https://github.com/fapost-jig/jig>.

The files are not edited: `jigtest_test.go` holds them to the manifest's hashes. Tests take them through
the package `jigtest`.

## Licences

Jig is under the MIT licence, `LICENSE`. `jig/ai/scripts/jig.mjs` holds code of
[yaml](https://github.com/eemeli/yaml) (ISC, `LICENSE-yaml`) and [zod](https://github.com/colinhacks/zod)
(MIT, `LICENSE-zod`).

## Refreshing it

In a project where that version of Jig is installed, replace `jig/` with the files its manifest lists, the
manifest and the two files of hooks, copied with `cp -p` so that the bytes and the modes stay. Take the new
section of `AGENTS.md` between the lines of `agents-section.md`, set `Version` in `jigtest.go` and the
version above.
