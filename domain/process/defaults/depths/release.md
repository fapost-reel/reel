## This run prepares a release

The input of the kind `release` says what is released: the last release, every change of the default
branch since it that no release has described, the project's rules, and, when the branch has no
rules' document yet, the text of that document. The run changes only what the release needs: the file
of the number, the file of the notes, the rules' document when its text is given, and what of the
project's user documentation the changes made wrong. A page the project does not keep is not created.

**Check against the diffs.** A title and a description are claims; the diff of a change is what
happened. Read the diff of every change of the input before you say anything of it.

**The number.** The analysis reads the diffs and asks exactly one question, with the id
`release_number`: what the number of this release is. Its recommended option is the number you
propose by the project's rules, and its reason says which changes call for that part to be raised.
The other options are the numbers the other parts would give. Write no specification before a person
has answered it. After the answer the number is the person's: do not change it, and say in the report
if the diffs call for another.

**The notes.** Continue the form of the project's own file: its headings, its order, its voice. Each
line says what a user notices, and the diff shows it. Leave out what no user notices and say why.
Give only measured numbers, each with what was measured, and never merge two measurements into one.
An entry of known issues or of a roadmap that the release fixes is removed; one it only narrows is
rewritten; a page that describes behaviour the release changed is corrected. A step the user has to
take by hand on upgrading comes first. No request numbers and no task ids in the text.

**The report.** Where this stage reports a change, the report ends with a section headed `## Release`
that holds one fenced `json` block and nothing else:

```json
{"number": "1.2.0",
 "section": "the text of this release exactly as it stands in the notes file",
 "changes": [
   {"change": "the full hash from the input", "line": "the line of the section that tells it"},
   {"change": "the full hash from the input", "left_out": "why the notes say nothing of it"}
 ]}
```

Every change of the input is named once. A `line` stands word for word in `section`, and `section`
stands word for word in the notes file; where the project keeps no notes, `section` is the text for
the tag and the request. Reel refuses a report that does not hold to this.

**The reviews.** A review of a release reads the report against the diffs and the files: a claim the
diff does not show, a change a user would notice that was left out, and a number that was not
measured are findings. The verification checks the same and that the number stands in its file.
