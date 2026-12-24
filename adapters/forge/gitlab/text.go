package gitlab

import (
	"regexp"
	"strings"

	"github.com/fapost-reel/reel/domain/forge"
)

// zeroWidth breaks what GitLab would act on and is not seen.
const zeroWidth = "\u200b"

// acts are what GitLab acts on in a description, a title or a commit message. Each match is broken
// after its first group. A broken one matches no more.
var acts = []*regexp.Regexp{
	// A quick action, such as /merge or /approve, at the first column of a line: GitLab carries it out.
	regexp.MustCompile(`(?m)^(/)[A-Za-z]`),
	// Mentions and references: @name, #1, !1, &1, %1, $1, ~label.
	regexp.MustCompile(`(?m)((?:^|[^A-Za-z0-9])@)[A-Za-z0-9_]`),
	regexp.MustCompile(`([#!&$])[0-9]`),
	// A percent after a letter or a slash is part of an encoded address.
	regexp.MustCompile(`(?m)((?:^|[^A-Za-z0-9/])%)[0-9]`),
	regexp.MustCompile(`(~)["A-Za-z0-9]`),
	regexp.MustCompile(`((?i:gl)-)[0-9]`),
	regexp.MustCompile(`(\[)(?i:[a-z_]+):[^\]\n]*[0-9]`),
	regexp.MustCompile(`((?i:/(?:issues|merge_requests|work_items|epics)/))[0-9]`),
	// A draft is told by how the title begins.
	regexp.MustCompile(`^(\s*[\[(]?(?i:dr))(?i:aft)(?:[\])]|:)`),
}

var (
	// closing is a word after which GitLab closes what follows, an issue of Jira among it.
	closing = regexp.MustCompile(`(?i)\b(?:clos(?:e[sd]?|ing)|fix(?:es|ed|ing)?|resolv(?:e[sd]?|ing)|implement(?:s|ed|ing)?)\b[^\n]*`)
	jira    = regexp.MustCompile(`([A-Z][A-Z0-9_]+-)[0-9]`)
)

func broken(text string, shape *regexp.Regexp) string {
	out, done := "", 0
	for _, m := range shape.FindAllStringSubmatchIndex(text, -1) {
		out += text[done:m[3]] + zeroWidth
		done = m[3]
	}
	return out + text[done:]
}

// Defuse breaks what GitLab would act on. It holds on its own, for a text that no other rule saw.
func (*Forge) Defuse(_ forge.Repository, text string) string {
	// GitLab takes carriage returns out before it looks for actions, so one could hide an action here.
	text = strings.ReplaceAll(text, "\r", "")
	for _, shape := range acts {
		text = broken(text, shape)
	}
	return closing.ReplaceAllStringFunc(text, func(rest string) string { return broken(rest, jira) })
}
