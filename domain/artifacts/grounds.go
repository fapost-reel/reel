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
// follows. "None of the criteria could be proven" is not one, and neither is one with an exception.
var noneLine = regexp.MustCompile("(?i)^[^\\pL\\pN]*(none( (found|known))?|n/a|нет|nothing( (is )?(broken|wrong|found))?|no (faults?|defects?)( (were )?found)?)[*_` ]*($|[.;:,()—–-])")

// exception takes back a "none" in whose sentence it stands, and laterOne at the start of a later one.
var (
	exception   = regexp.MustCompile(`(?i)\b(but|except|apart|however)\b`)
	laterOne    = regexp.MustCompile(`(?i)[.;]\s+(but|except|apart|however)\b`)
	sentenceEnd = regexp.MustCompile(`[.;](\s|$)`)
)

// noProof is what stands for no proof of a fault.
var noProof = regexp.MustCompile(`(?i)^[^\pL\pN]*((not checked|could not be run)($|[^\pL\pN])|none\s*($|[^\s\pL\pN]))`)

// openWord begins the last cell of a criterion that is not met or not proven, whatever is said after it.
var openWord = regexp.MustCompile(`(?i)^[^\pL\pN]*(not (yet )?(met|checked|proven|verified)|unmet|unproven|partly|partially)($|[^\pL\pN])`)

// ruleOrComment is a line that says nothing: a break between sections or a comment of Markdown.
var ruleOrComment = regexp.MustCompile(`^\s*((-\s*){3,}|(\*\s*){3,}|(_\s*){3,}|<!--.*-->)\s*$`)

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
		// Doubt counts as a fault, in whatever words: read as a failure, it is repaired.
		if saysFault(text) {
			return nil
		}
		lines := entries(text, "not proven")
		bad := slices.ContainsFunc(lines, func(line string) bool { _, ok := unprovenLine(line); return !ok })
		if len(lines) == 0 || bad {
			return refuse("it says unproven, and its `## Not proven` has to hold a line for each thing that is not proven, each in the form " + openForm + ".")
		}
	case "passed":
		if saysFault(text) {
			return refuse("it says passed, and its `## Faults` names something. Write `result: failed`, or `None` there.")
		}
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

// groundNames are the names Reel reads a verification's grounds by.
var groundNames = []string{"criteria", "faults", "not proven"}

// grounds are the lines under every heading of level two or three with the name, a number before it or not.
func grounds(text []textLine, name string) (out []textLine) {
	in := 0
	for _, l := range text {
		level, title := l.heading()
		title = strings.TrimSpace(numbered.ReplaceAllString(title, ""))
		switch {
		case (level == 2 || level == 3) && slices.Contains(groundNames, title):
			in = 0
			if title == name {
				in = level
			}
		case level > 0 && level <= in:
			in = 0
		case in > 0 && level > 0:
			out = append(out, textLine{}) // a deeper heading ends a paragraph
		case in > 0:
			out = append(out, l)
		}
	}
	return out
}

// entries are the paragraphs, items and rows of a section that say something: no detail indented under another,
// not in code and no word that there is none.
func entries(text []textLine, name string) (out []string) {
	// base is how far the first line that counts is indented, and open whether the next line goes on with the last.
	base, open := -1, false
	var blocks []string
	for _, l := range grounds(text, name) {
		line := strings.TrimSpace(l.text)
		if line == "" || l.fenced || ruleOrComment.MatchString(l.text) {
			open = false
			continue
		}
		depth := len(l.text) - len(strings.TrimLeft(l.text, " \t"))
		if depth > 3 || strings.HasPrefix(l.text, "\t") || base >= 0 && depth > base {
			continue
		}
		if base < 0 {
			base = depth
		}
		if open && !listed(line) {
			blocks[len(blocks)-1] += " " + line
			continue
		}
		blocks, open = append(blocks, line), true
	}
	for _, block := range blocks {
		// A criterion that is open may stand in the sentence after the word, and a pass must not hide it.
		if !saysNone(block) || name == "not proven" && laterOne.MatchString(block) {
			out = append(out, block)
		}
	}
	return out
}

// saysNone reports whether a paragraph says there is nothing, whatever it remarks after that sentence.
func saysNone(block string) bool {
	if strings.Contains(block, "|") || !noneLine.MatchString(block) {
		return false
	}
	sentence := block
	if end := sentenceEnd.FindStringIndex(block); end != nil {
		sentence = block[:end[0]]
	}
	return !exception.MatchString(sentence)
}

// listed reports whether a line stands in a list or a table, as one that names a thing does.
func listed(line string) bool {
	_, ok := item(line)
	return ok || strings.Contains(line, "|") || numbered.MatchString(line)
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

// openCriterion reports whether a row of the table of criteria ends in "not met", "not checked" or the like.
func openCriterion(text []textLine) bool {
	return slices.ContainsFunc(grounds(text, "criteria"), func(l textLine) bool {
		if l.fenced || !strings.Contains(l.text, "|") {
			return false
		}
		word := func(cell string) string { return strings.ToLower(strings.Trim(cell, emphasis+" .,;:!")) }
		cells := cellsOf(strings.TrimSpace(l.text))
		for _, cell := range slices.Backward(cells) {
			if last := word(cell); last != "" {
				// A last column of remarks may begin with "partly" beside a criterion that is met.
				met := strings.HasPrefix(last, "part") && slices.ContainsFunc(cells, func(c string) bool { return word(c) == "met" })
				return openWord.MatchString(cell) && !met
			}
		}
		return false
	})
}
