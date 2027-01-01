package artifacts

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// A verification says what its result rests on in rows, one for each criterion, risk, rule or check. Reel
// reads the fields of the agent's rows alone, so no output of a check passes for the agent's word, and no
// text of a field is read for what it says.

const (
	// NoGrounds begins every message of CheckGrounds.
	NoGrounds = "the verification does not say what it rests on"
	// NeedsPort is the note of Reel's section where a port of this Mac was refused and opening it would help.
	NeedsPort = "A check needs a port of this Mac, which the project's access of checks does not give."
	// agentHeading is where the agent's part begins in a document Reel wrote.
	agentHeading = "\n## The agent's report\n"
	// seenCheck begins a line of Reel's section that names a check of a pull request.
	seenCheck = "check seen in CI: "
	// leftAs begins a line of Reel's section that gives a name left to CI as a row writes it.
	leftAs = "name left to CI: "

	rowForms = "write one row under `## Judged` for each criterion, risk or rule, and for each check that was run: `- proven | <what> | <what proves it>`, " +
		"`- broken | <what> | <what showed it>`, `- accepted | <what> | <the person's words>`, `- unproven | <what> | <why it cannot be proven here>`, " +
		"which may end with `| <what could not run here, as Reel wrote it>`, or " +
		"`- ci | <what> | <the name left to CI, as Reel wrote it> | <the check, as Reel lists it>`, and `judged: <n>` in the front matter, n the number of rows"
)

// Row is a row of a verification. Word is "proven", "broken", "accepted", "unproven" or "ci", Proof what the
// word rests on, of a "ci" row the name left to CI, and Check the check of a pull request such a row names.
// Left is what an "unproven" row names of what Reel says could not run here.
type Row struct{ Word, What, Proof, Check, Left string }

// Unproven is one thing a verification says it could not prove here.
type Unproven struct{ What, Why, Left string }

// CIRow is a criterion that only a check of the pull request proves.
type CIRow struct {
	What  string `json:"what"`
	Left  string `json:"left"`
	Check string `json:"check"`
}

// Accepted is a criterion a person accepted or withdrew, with their words.
type Accepted struct{ What, Words string }

var rowStart = regexp.MustCompile(`^([-*+]|[0-9]+[.)])([ \t]|$)`)

// rowsOf are the rows of a verification, or why they cannot be read.
func rowsOf(content []byte) (out []Row, why string) {
	list, _ := under(agentPart(content), "judged")
	cannot := CannotRun(content)
	for _, l := range list {
		if l.fenced || !rowStart.MatchString(l.text) || thematic.MatchString(l.text) {
			continue
		}
		row, why := rowOf(l.text, cannot)
		if why != "" {
			return nil, why
		}
		out = append(out, row)
	}
	said, _ := jigformat.ParseDocument(content).Get("judged")
	if n, err := strconv.Atoi(said); err != nil || n != len(out) {
		return nil, fmt.Sprintf("its front matter says `judged: %s` and `## Judged` holds %d rows", said, len(out))
	}
	return out, ""
}

// thematic is a line that only separates, which begins as an item does.
var thematic = regexp.MustCompile(`^([-*_][ \t]*){3,}$`)

func rowOf(line string, cannot []string) (Row, string) {
	bad := func(why string) (Row, string) { return Row{}, fmt.Sprintf("the row %q %s", quoted(line), why) }
	rest, ok := item(line)
	if !ok {
		return bad("does not begin with `- `")
	}
	parts := strings.Split(rest, "|")
	row := Row{Word: fixedValue(parts[0], "proven", "broken", "accepted", "unproven", "ci")}
	switch {
	case row.Word == "":
		return bad("does not begin with proven, broken, accepted, unproven or ci")
	case row.Word == "ci" && len(parts) != 4:
		return bad("does not have the four fields of a `ci` row")
	case len(parts) < 3:
		return bad("does not have three fields")
	}
	row.What = oneLine(unmarked(parts[1]))
	if row.Word == "ci" {
		row.Proof, row.Check = nameOf(parts[2]), nameOf(parts[3])
	} else {
		if last := len(parts) - 1; row.Word == "unproven" && last >= 3 {
			if name := nameOf(parts[last]); slices.Contains(cannot, name) {
				row.Left, parts = name, parts[:last]
			}
		}
		row.Proof = oneLine(strings.Join(parts[2:], "|"))
	}
	if row.What == "" || unmarked(row.Proof) == "" || row.Word == "ci" && row.Check == "" {
		return bad("has an empty field")
	}
	return row, ""
}

// nameOf is the name of a check in a field, in backticks or not. A name is compared as it is.
func nameOf(field string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(field), "`"))
}

// resultOfRows is the result that follows from rows, "" for none.
func resultOfRows(rows []Row) string {
	switch {
	case len(rows) == 0:
		return ""
	case slices.ContainsFunc(rows, func(r Row) bool { return r.Word == "broken" }):
		return "failed"
	case slices.ContainsFunc(rows, func(r Row) bool { return r.Word == "unproven" || r.Word == "ci" }):
		return "unproven"
	}
	return "passed"
}

// UnprovenOf are the things a verification says it could not prove here, none for one that says anything
// but "unproven".
func UnprovenOf(content []byte) (out []Unproven) {
	if resultWord(content) != "unproven" {
		return nil
	}
	rows, _ := rowsOf(content)
	for _, r := range rows {
		if r.Word == "unproven" {
			out = append(out, Unproven{r.What, r.Proof, r.Left})
		}
	}
	return out
}

// BrokenOf are the criteria the agent of a verification judged broken.
func BrokenOf(content []byte) (out []string) {
	rows, _ := rowsOf(content)
	for _, r := range rows {
		if r.Word == "broken" {
			out = append(out, r.What)
		}
	}
	return out
}

// CIRows are the criteria a verification leaves to a check of the pull request.
func CIRows(content []byte) (out []CIRow) {
	rows, _ := rowsOf(content)
	for _, r := range rows {
		if r.Word == "ci" {
			out = append(out, CIRow{r.What, r.Proof, r.Check})
		}
	}
	return out
}

// AcceptedRows are the criteria a person accepted, as a verification says it.
func AcceptedRows(content []byte) (out []Accepted) {
	rows, _ := rowsOf(content)
	for _, r := range rows {
		if r.Word == "accepted" {
			out = append(out, Accepted{r.What, r.Proof})
		}
	}
	return out
}

// onlyCI reports whether nothing is open in a verification but checks of the pull request and what Reel
// says could not run here.
func onlyCI(content []byte) bool {
	rows, why := rowsOf(content)
	return why == "" && slices.ContainsFunc(rows, func(r Row) bool { return r.Word == "ci" || r.Word == "unproven" }) &&
		!slices.ContainsFunc(rows, func(r Row) bool { return r.Word == "broken" || r.Word == "unproven" && r.Left == "" })
}

// SeenChecks is what Reel's section says of the checks seen on the pull requests of a project, "" for none.
// A name a row cannot hold as it is, is left out.
func SeenChecks(names []string) string {
	var lines []string
	for _, name := range names {
		if name != "" && !strings.ContainsAny(name, "\r\n|") && nameOf(name) == name {
			lines = append(lines, seenCheck+name)
		}
	}
	return strings.Join(lines, "\n")
}

// LeftAs is what Reel's section says of the names left to CI, each as a row writes it.
func LeftAs(left []string) string {
	lines := make([]string, len(left))
	for i, name := range left {
		lines[i] = leftAs + name
	}
	return strings.Join(lines, "\n")
}

// namedChecks are the checks of pull requests that Reel's section names.
func namedChecks(content []byte) (out []string) {
	for _, line := range wholeSection(content) {
		if name, ok := strings.CutPrefix(line, seenCheck); ok {
			out = append(out, name)
		}
	}
	return out
}

// Asked is what the stage of a verification was given, and its rows are held to.
type Asked struct {
	// Agreed says that it was given what a person agreed about it in a conversation.
	Agreed bool
	// Named holds a row `unproven` or `ci` to one of Names.
	Named bool
	// Names are what the documents of the task asked to be proven, as Names reads them.
	Names []string
	// Accepted are the criteria a person accepted on the page, each to come back in their words.
	Accepted []Accepted
	// TakenBack are those they accepted and took back since: no row says accepted in those words.
	TakenBack []Accepted
	// Confirm sends back a row unproven that Reel's own records do not bear out.
	Confirm bool
}

// CheckGrounds refuses a verification whose result is not borne out by its rows. framed says that Reel
// wrote the start of the document: then a failure of its own checks needs no rows.
func CheckGrounds(content []byte, framed bool, asked Asked) error {
	if checks := ChecksOf(content); framed && (checks == "failed" || checks == "blocked") {
		return nil
	}
	refuse := func(why string) error { return errors.New(NoGrounds + ": " + why + ". To mend it, " + rowForms + ".") }
	rows, why := rowsOf(content)
	switch {
	case why != "":
		return refuse(why)
	case len(rows) == 0:
		return refuse("`## Judged` holds no row")
	}
	// Before the names of CI: their message says to write `unproven`, which what nobody named may not be either.
	if err := checkNamed(rows, asked); err != nil {
		return err
	}
	var left, seen []string
	if framed {
		left, seen = LeftToCI(content), namedChecks(content)
	}
	for _, r := range rows {
		switch {
		case r.Word == "ci" && !slices.Contains(left, r.Proof):
			return refuse(fmt.Sprintf("the row of %q names %q as left to CI, and Reel %s; without such a name write `unproven`", r.What, r.Proof, namesOf("left", left)))
		case r.Word == "ci" && !slices.Contains(seen, r.Check):
			return refuse(fmt.Sprintf("the row of %q names the check %q, and Reel %s; without such a name write `unproven`", r.What, r.Check, namesOf("saw on pull requests", seen)))
		}
	}
	if said, want := resultWord(content), resultOfRows(rows); said != want {
		return refuse(fmt.Sprintf("it says `result: %s`, and its rows make it `%s`", said, want))
	}
	if asked.Confirm && resultWord(content) == "unproven" {
		for _, r := range rows {
			if r.Word == "unproven" && r.Left == "" {
				return refuse(fmt.Sprintf("nothing Reel saw keeps %q from being checked here; prove it in another way (run a check of it, "+
					"read the code line by line, exercise it); only if the very check that proves it is one Reel could not run, end its row "+
					"with that name as Reel wrote it after `could not run here:`", r.What))
			}
		}
	}
	return nil
}

func namesOf(how string, names []string) string {
	if len(names) == 0 {
		return how + " nothing"
	}
	return how + " these: " + `"` + strings.Join(names, `", "`) + `"`
}

// Advice is what a person can do about what was not proven, in Reel's words: from the section Reel wrote,
// which is the caller's to know.
func Advice(content []byte) string {
	out := PortAdvice(content)
	if _, without := RanHere(content); len(without) > 0 {
		out = strings.TrimSpace(out + " Reel does not run the checks of " + strings.Join(without, ", ") + ".")
	}
	return out
}

// refusedLine is a check that the sandbox or the closed network blocked.
var refusedLine = regexp.MustCompile(`^([^:\s][^:]*: .+?): blocked \((?:(packages [^:]+):)?.*the sandbox or the closed network refused`)

// PortAdvice is the part of Advice about the ports of this Mac, "" where the section of Reel does not say
// that one is needed. It names what was not judged here.
func PortAdvice(content []byte) string {
	lines := section(content)
	if !slices.Contains(lines, NeedsPort) {
		return ""
	}
	var names []string
	for _, line := range results(lines) {
		if strings.HasPrefix(line, "hooks.") {
			continue
		}
		if name, ok := LeftName(line); ok {
			names = append(names, name)
		} else if m := refusedLine.FindStringSubmatch(line); m != nil {
			names = append(names, strings.TrimSuffix(m[1]+", "+m[2], ", "))
		}
	}
	out := `To prove it here, open this Mac's ports in the project's settings, Access of checks, then press "Verify again"`
	if len(names) > 0 {
		out += ": " + strings.Join(slices.Compact(names), "; ")
	}
	return out + "."
}

// resultWord is the result as the front matter has it.
func resultWord(content []byte) string {
	result, _ := jigformat.ParseDocument(content).Get("result")
	return result
}

// agentPart is what the agent wrote, cut before it is read as Markdown: a block of code in the output Reel
// quotes would hide the rest. A document Reel wrote alone has none.
func agentPart(content []byte) []textLine {
	body := "\n" + strings.ReplaceAll(string(bytes.TrimSpace(jigformat.ParseDocument(content).Body())), "\r\n", "\n") + "\n"
	if _, after, ok := strings.Cut(body, agentHeading); ok {
		body = after
	} else if section(content) != nil {
		body = ""
	}
	return markdown(body)
}
