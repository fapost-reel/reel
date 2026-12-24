## An urgent fix

This repairs one bug, urgently. Change only what the repair needs.

One test has to reproduce the bug. Name its file by its path in a table headed `What can break`, and keep that
table in what you leave. You need not see the test fail first. Reel itself runs the named test alone on the
change and refuses a hotfix that names none or whose test does not pass so.
