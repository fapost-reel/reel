<!-- reel:begin -->
<!-- Written by `reel attach` and taken away by `reel detach`. Your own rules belong outside the markers. -->

## This project is run by Reel

Reel, a program on the developer's Mac, takes tasks through their stages: analysis, code, review, checks, pull request.
Work with it through the tools of its MCP server `reel` (`.mcp.json`, `.codex/config.toml`); the skill `reel` says how.
The person decides on Reel's page.

- **Knowledge** is in `.ai/knowledge/` and outranks an agent's own memory. Read `GLOSSARY.md` for the project's words,
  `RULES.md` for what must hold, `ARCHITECTURE.md` for the boundaries, and in `adr/`, `conventions/`, `features/` and
  `domains/` the documents whose `paths` match the files you change. Never contradict an accepted decision in silence:
  propose a new one.
- **Specifications** are in `.ai/specs/`: plans, not knowledge.
- **Tasks and the queue** are in `.ai/workspace/` and `.ai/runtime/`, on one machine only. Change them through Reel's tools, not by hand.

<!-- reel:end -->
