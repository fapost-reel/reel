---
id: convention-yaml-for-people-json-for-programs
type: convention
status: active
domains: []
paths:
  - "domain/process/**"
  - "domain/artifacts/**"
  - "adapters/**"
summary: Which of Reel's own files are YAML and which data is JSON, and how strictly YAML is read.
reviewed_at: 2026-12-22
---
# YAML for files a person edits, JSON for what programs exchange

## Practice

- A file of Reel's own that a person reads and edits is YAML, such as a project's process file.
- What one program writes for another is JSON: the questions and answers of a stage, values stored in the
  database, recorded event streams.
- A YAML file is read strictly: an unknown or repeated field, an empty file and a second document are errors.
- The `change` artifact is text with a length before each part, not JSON: the next stage's agent reads it, and JSON
  would escape every line of the patch.
- Files in Jig's formats keep those formats.

## Example

`.reel/process.yaml` holds a project's routes and executors, with comments that say why. A stage's questions
are JSON, because an agent writes them and Reel parses them.

## Rationale

YAML is easier to read and holds comments. JSON has one way to write a value and needs no library, which fits
what no person edits. YAML needs a library, so an adapter reads it: packages under `domain/` import only the
standard library.
