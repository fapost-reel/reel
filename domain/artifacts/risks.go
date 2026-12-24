package artifacts

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The table of what can break is data: the tests it names are the ones Reel asks evidence of. It is
// read as Jig reads it (redfirst.ts).

const riskHeader = "What can break"

var (
	riskMarks = strings.NewReplacer("*", "", "_", "", "`", "")
	riskRule  = regexp.MustCompile(`^\|[\s:|-]+$`)
	inTicks   = regexp.MustCompile("`([^`]+)`")
)

// RiskTable gives the paths in backticks of the rows of every table whose first header cell is "What
// can break"; found says there is such a table.
func RiskTable(text []byte) (paths []string, found bool) {
	in := false
	for raw := range strings.SplitSeq(string(text), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case !strings.HasPrefix(line, "|"):
			in = false
		case !in:
			first := strings.Split(line, "|")[1]
			in = strings.TrimSpace(riskMarks.Replace(first)) == riskHeader
			found = found || in
		case !riskRule.MatchString(line):
			for _, m := range inTicks.FindAllStringSubmatch(line, -1) {
				if p := riskPath(m[1]); p != "" && !slices.Contains(paths, p) {
					paths = append(paths, p)
				}
			}
		}
	}
	return paths, found
}

// riskPath is the path a text in backticks names, "" for one that names none in the project. The
// path comes first: a line, the name of a test and an anchor after it are not part of it.
func riskPath(text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return ""
	}
	name, _, _ := strings.Cut(words[0], "#")
	name, _, _ = strings.Cut(name, ":")
	if name == "" {
		return ""
	}
	name = path.Clean(name)
	if path.IsAbs(name) || name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return ""
	}
	return name
}

// Skip is a line of "## Tests not seen red first" of a change report: "- <path> | <why>".
type Skip struct{ Path, Reason string }

const skipSection = "tests not seen red first"

// Skips are the tests a change report says were not seen red. A line without a reason is none, and a
// later line of a path wins.
func Skips(summary string) (out []Skip) {
	for _, p := range parts(summary) {
		if p.name != skipSection {
			continue
		}
		for _, l := range p.lines {
			rest, ok := item(strings.TrimSpace(l.text))
			name, reason, cut := strings.Cut(rest, "|")
			s := Skip{riskPath(unmarked(name)), oneLine(reason)}
			if l.fenced || !ok || !cut || s.Path == "" || s.Reason == "" {
				continue
			}
			if i := slices.IndexFunc(out, func(x Skip) bool { return x.Path == s.Path }); i >= 0 {
				out[i] = s
			} else {
				out = append(out, s)
			}
		}
	}
	return out
}

// SkipsText is the canonical text of the skips of a report, to compare two reports; "" for none.
func SkipsText(summary string) string {
	skips := Skips(summary)
	slices.SortFunc(skips, func(a, b Skip) int { return strings.Compare(a.Path, b.Path) })
	var out strings.Builder
	for _, s := range skips {
		out.WriteString("- " + s.Path + " | " + s.Reason + "\n")
	}
	return out.String()
}

// Evidence is what a verification is asked to prove of the tests.
type Evidence struct {
	Hotfix bool
	Tests  []string // of the risk tables, each once
	Skips  []Skip
}

var evidenceLine = regexp.MustCompile(`^(risk|bug) test: ([^:]+): (pass|skip) \((.*)\)$`)

// EvidenceNotes are what a pull request says of the tests, from the lines of Reel's section of a
// verification.
func EvidenceNotes(verification []byte) (out []string) {
	_, section, found := strings.Cut("\n"+string(verification), "\n## Checks run by Reel\n")
	if !found {
		return nil
	}
	for line := range strings.SplitSeq(section, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		m := evidenceLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		kind, name, state, note := m[1], "`"+m[2]+"`", m[3], m[4]
		switch {
		case kind == "bug" && state == "pass":
			out = append(out, "Bug test: "+name+", seen passing by itself.")
		case kind == "bug":
			out = append(out, "Bug test: "+name+": "+note)
		case state == "skip":
			out = append(out, "Not seen red first: "+name+": "+strings.TrimPrefix(note, "not seen red first: "))
		}
	}
	return out
}
