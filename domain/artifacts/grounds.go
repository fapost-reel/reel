package artifacts

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// A verification says what its result rests on: a failure names what is broken, "unproven" what could not be
// proven here, and a pass leaves neither. Reel reads it of the agent's part alone, so no output of a check
// passes for the agent's word.

const (
	// NoGrounds begins every message of CheckGrounds.
	NoGrounds = "the verification does not say what it rests on"
	// NeedsPort is the note of Reel's section where a port of this Mac was refused and opening it would help.
	NeedsPort = "A check needs a port of this Mac, which the project's access of checks does not give."
	// agentHeading is where the agent's part begins in a document Reel wrote.
	agentHeading = "\n## The agent's report\n"

	faultForm = "`- check | <the check> | <what it showed>` or `- criterion | <the criterion, risk or rule> | <what proves it is broken>`"
	openForm  = "`- <what> | <why it cannot be proven here>`"
)

// noneLine is a line of a section that says there is nothing: the words alone, or ended before what
// follows. "None of the criteria could be proven" is not one.
var noneLine = regexp.MustCompile("(?i)^[\\W_]*(none|n/a|nothing( (is )?(broken|wrong|found))?|no (faults?|defects?)( (were )?found)?)[*_` ]*($|[.;:,()—–-])")

// noProof is what stands for no proof of a fault.
var noProof = regexp.MustCompile(`(?i)^[\W_]*(not checked|could not be run|none)\s*($|[^\sA-Za-z0-9])`)

// Unproven is one thing a verification says it could not prove here.
type Unproven struct{ What, Why string }

// UnprovenOf are the things a verification says it could not prove here, none for one that says anything
// else than "unproven", or names a fault too.
func UnprovenOf(content []byte) []Unproven {
	if resultWord(content) != "unproven" {
		return nil
	}
	text := agentPart(content)
	if saysFault(text) {
		return nil
	}
	var out []Unproven
	for _, line := range entries(text, "not proven") {
		if u, ok := unprovenLine(line); ok {
			out = append(out, u)
		}
	}
	return out
}

// CheckGrounds refuses a verification whose result is not borne out by what it says. framed says that Reel
// wrote the start of the document: then a failure of its own checks needs no word of the agent.
func CheckGrounds(content []byte, framed bool) error {
	text := agentPart(content)
	refuse := func(why string) error { return errors.New(NoGrounds + ": " + why) }
	switch resultWord(content) {
	case "failed":
		if checks := ChecksOf(content); framed && (checks == "failed" || checks == "blocked") {
			return nil
		}
		if slices.ContainsFunc(entries(text, "faults"), isFault) {
			return nil
		}
		return refuse("it says failed, and its `## Faults` has no line in the form " + faultForm +
			". If nothing is broken and something cannot be proven here, write `result: unproven` with its lines under `## Not proven`.")
	case "unproven":
		// Doubt counts as a fault: read as a failure, it is repaired.
		if saysFault(text) {
			return nil
		}
		lines := entries(text, "not proven")
		bad := slices.ContainsFunc(lines, func(line string) bool { _, ok := unprovenLine(line); return !ok })
		if len(lines) == 0 || bad {
			return refuse("it says unproven, and its `## Not proven` has to hold a line for each thing that is not proven, each in the form " + openForm + ".")
		}
	case "passed":
		if len(entries(text, "not proven")) > 0 {
			return refuse("it says passed, and its `## Not proven` names something. A verification passes only when all is proven: write `result: unproven`, or `None` there.")
		}
		if openCriterion(text) {
			return refuse("it says passed, and a row of its `## Criteria` table says not met or not checked. Write `result: failed` with a line under `## Faults` in the form " +
				faultForm + ", or `result: unproven` with a line under `## Not proven` in the form " + openForm + ".")
		}
	}
	return nil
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
// quotes would hide the rest.
func agentPart(content []byte) []textLine {
	body := "\n" + strings.ReplaceAll(string(bytes.TrimSpace(jigformat.ParseDocument(content).Body())), "\r\n", "\n") + "\n"
	if _, after, ok := strings.Cut(body, agentHeading); ok {
		body = after
	}
	return markdown(body)
}

// entries are the lines of a section that say something: not indented, not in code, no heading and no
// word that there is none.
func entries(text []textLine, name string) (out []string) {
	lines, _ := under(text, name)
	for _, l := range lines {
		line := strings.TrimRight(l.text, " \t")
		if level, _ := l.heading(); level > 0 || l.fenced || indented(l.text) || line == "" || !strings.Contains(line, "|") && noneLine.MatchString(line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

// saysFault reports whether the section of faults holds anything at all.
func saysFault(text []textLine) bool { return len(entries(text, "faults")) > 0 }

func isFault(line string) bool {
	rest, ok := item(line)
	parts := strings.SplitN(rest, "|", 3)
	if !ok || len(parts) != 3 {
		return false
	}
	kind, what, proof := strings.ToLower(unmarked(parts[0])), unmarked(parts[1]), unmarked(parts[2])
	return (kind == "check" || kind == "criterion") && what != "" && proof != "" && !noProof.MatchString(proof)
}

func unprovenLine(line string) (Unproven, bool) {
	rest, ok := item(line)
	what, why, cut := strings.Cut(rest, "|")
	u := Unproven{What: oneLine(unmarked(what)), Why: oneLine(why)}
	return u, ok && cut && u.What != "" && u.Why != ""
}

// openCriterion reports whether a row of the table of criteria ends in "not met" or "not checked".
func openCriterion(text []textLine) bool {
	lines, _ := under(text, "criteria")
	return slices.ContainsFunc(lines, func(l textLine) bool {
		row := strings.TrimSpace(l.text)
		if l.fenced || !strings.HasPrefix(row, "|") {
			return false
		}
		cells := cellsOf(row)
		for _, cell := range slices.Backward(cells) {
			if word := strings.ToLower(strings.Trim(cell, emphasis+" .,;:!")); word != "" {
				return word == "not met" || word == "not checked"
			}
		}
		return false
	})
}
