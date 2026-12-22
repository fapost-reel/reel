package process

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	// contractName is the common part of every instruction, which only Reel writes.
	contractName   = "contract"
	sectionsSuffix = ".sections.md"
)

// assemble gives each stage its instruction: the contract, the form Reel checks in the stage's
// output, then Reel's text of the stage or what the project puts in its place, whole or by
// sections. outputs has every stage with the kind it writes.
func assemble(outputs map[string]artifacts.Kind, files map[string][]byte) (map[string][]byte, error) {
	stages := slices.Sorted(maps.Keys(outputs))
	whole, parts := map[string]string{}, map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := InstructionsDir + "/" + name
		stage, isParts := strings.CutSuffix(name, sectionsSuffix)
		into := parts
		if !isParts {
			var ok bool
			if stage, ok = strings.CutSuffix(name, ".md"); !ok {
				return nil, invalid(path, "is neither <stage>.md nor <stage>%s", sectionsSuffix)
			}
			into = whole
		}
		switch {
		case stage == contractName:
			return nil, invalid(path, "the stage contract is Reel's and is not replaced")
		case stage == Ship:
			return nil, invalid(path, "the stage %s is Reel's own and takes no instruction", Ship)
		case !slices.Contains(stages, stage):
			return nil, invalid(path, "there is no stage %q", stage)
		case !utf8.Valid(files[name]):
			return nil, invalid(path, "is not UTF-8")
		}
		into[stage] = normalise(files[name])
		if into[stage] == "" {
			return nil, invalid(path, "is empty")
		}
	}

	contract := normalise(defaultText("instructions/" + contractName + ".md"))
	out := map[string][]byte{}
	for _, stage := range stages {
		// No agent is told anything: Reel does it.
		if stage == Ship {
			continue
		}
		text := normalise(defaultText("instructions/" + stage + ".md"))
		replacement, replaced := whole[stage]
		sections, bySection := parts[stage]
		switch {
		case replaced && bySection:
			return nil, invalid(InstructionsDir+"/"+stage+".md", "and %s%s cannot both be there", stage, sectionsSuffix)
		case replaced:
			text = replacement
		case bySection:
			var err error
			if text, err = replace(InstructionsDir+"/"+stage+sectionsSuffix, text, sections); err != nil {
				return nil, err
			}
		}
		if text == "" {
			return nil, invalid(ProjectPath, "stages.%s: the stage has no instruction, add %s/%s.md", stage, InstructionsDir, stage)
		}
		// The form is apart from the text, so that a project's text cannot drop what Reel parses.
		form := normalise(defaultText("forms/" + string(outputs[stage]) + ".md"))
		if form != "" {
			form += "\n"
		}
		out[stage] = []byte(contract + "\n" + form + text)
	}
	return out, nil
}

// normalise makes a version depend on the text and not on the editor: no byte order mark, LF, and
// one newline at the end. A blank text is "".
func normalise(b []byte) string {
	s := strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n")
	lines := trimBlank(strings.Split(s, "\n"))
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// section is a "## " heading with what follows it up to the next one. The first section of a text
// has no heading and holds what stands before it.
type section struct {
	heading string
	lines   []string
}

// split cuts a normalised text at its headings. A line inside fenced code is not one; open says
// that a fence was never closed.
func split(text string) (sections []section, open bool) {
	sections = []section{{}}
	fence := ""
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		// Four spaces make indented code, not a fence.
		code := strings.TrimLeft(line, " ")
		marker := code[:len(code)-len(strings.TrimLeft(code, "`~"))]
		if len(line)-len(code) > 3 {
			marker = ""
		}
		switch {
		case fence != "":
			if strings.HasPrefix(marker, fence) && strings.TrimSpace(code[len(marker):]) == "" {
				fence = ""
			}
		case len(marker) >= 3 && strings.Count(marker, marker[:1]) == len(marker):
			// Backticks after the marker make it inline code.
			if marker[0] == '~' || !strings.Contains(code[len(marker):], "`") {
				fence = marker
			}
		case strings.HasPrefix(line, "## "):
			sections = append(sections, section{heading: strings.TrimRight(line, " \t")})
		}
		last := &sections[len(sections)-1]
		last.lines = append(last.lines, line)
	}
	return sections, fence != ""
}

// replace puts each section of a project's file in the place of the one with its heading. The
// blank lines after the replaced section stay.
func replace(path, text, file string) (string, error) {
	own, open := split(file)
	if open {
		return "", invalid(path, "a block of code is never closed")
	}
	if len(trimBlank(own[0].lines)) > 0 {
		return "", invalid(path, "has text before its first \"## \" heading")
	}
	sections, _ := split(text)
	done := map[string]bool{}
	for _, s := range own[1:] {
		at := slices.IndexFunc(sections, func(x section) bool { return x.heading == s.heading })
		switch {
		case done[s.heading]:
			return "", invalid(path, "repeats %q", s.heading)
		case at < 0:
			return "", invalid(path, "Reel's text has no section %q", s.heading)
		}
		done[s.heading] = true
		old := sections[at].lines
		sections[at].lines = append(slices.Clone(trimBlank(s.lines)), old[len(trimBlank(old)):]...)
	}
	var lines []string
	for _, s := range sections {
		lines = append(lines, s.lines...)
	}
	return normalise([]byte(strings.Join(lines, "\n"))), nil
}
