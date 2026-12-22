# Fixtures: files written by Jig

`corpus/` holds files as Jig 1.4.0 left them on disk. The tests in this package read and write every one of
them and must lose nothing.

| Directory | Where the files come from |
|---|---|
| `corpus/jig/` | knowledge and specifications of Jig's public repository, `fapost-jig/jig`, commit `97b76e24` (release 1.4.0); licence in `LICENSE-jig` |
| `corpus/sample/` | a throwaway project made for this corpus; every file was written by Jig 1.4.0 commands, except the text of `task.md` and `design.md` of `refund-limit` |
| `corpus/reel/` | Reel's own queue, roadmap and two of its tasks, on 2026-12-22 |

Inside each, `knowledge/` and `specs/` are Jig's `.ai/knowledge/` and `.ai/specs/`, `tasks/` is
`.ai/workspace/tasks/` and `queue` is `.ai/runtime/queue`.

One value is not Jig's: `review_session` in `corpus/sample/tasks/refund-limit/receipt` is a zero id in place
of a real session's.

Jig keeps more files in a task folder that Reel neither reads nor edits: `context`, `context-cache`, `notify` and
the logs in `red-first.d/`. They are not in the corpus. `change` is one of them and is kept as an example of a file
passed through as it is.

`waivers` and `red-first` are tables like `findings`, but the corpus has no file of either; add one when a real
project has it.

`golden/` holds corpus files after one edit by this package, each read back once by Jig 1.4.0.

## Adding or refreshing a file

- Copy it with `cp`; an editor or a formatter may change the bytes the test is about. `.gitattributes` here
  keeps git from doing the same.
- This repository will be public. Take no file that names a person's machine, somebody else's project, a customer or a
  private repository; leave the file out rather than edit it.
- Update the number of files in `corpus_test.go`. It is there because an ignored or forgotten fixture would
  otherwise go unnoticed.
