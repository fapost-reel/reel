package lead

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/release"
)

// ReleaseOption is one ready answer to what a project shows of how it releases in two ways, or none.
type ReleaseOption struct{ Value, Label string }

// ReleaseChoice is one line of the rules a person chooses before the release begins.
type ReleaseChoice struct {
	ID, Text    string
	Options     []ReleaseOption
	Recommended string
}

const (
	numberChoice, notesChoice, tagChoice = "number", "notes", "tag"
	noTag, onlyInTag                     = "none", "Only in the tag"
	workflows, gitlabCI                  = ".github/workflows", ".gitlab-ci.yml"
)

const (
	raisedAsBefore = "As in the earlier releases and their notes: what raised a part of the number there raises it here."
	raisedAsUsual  = "A break raises the first part of the number, something new the middle one, a fix the last."
)

// lookedAt is how many files at the top are read for the number.
const lookedAt = 80

var (
	changelogName = regexp.MustCompile(`(?i)^(change[-_ ]?log|changes|history|news|releases?|release[-_ ]?notes)(\.[a-z]+)?$`)
	changelog     = regexp.MustCompile(`(?i)^change[-_ ]?log`)
	versionWord   = regexp.MustCompile(`(?i)\bversion\b`)
	// manifests may declare the number of a project that has released none yet.
	manifests = []string{"VERSION", "package.json", "pyproject.toml", "Cargo.toml", "composer.json"}
	// What names the versions of other programs may hold the same number, and none of it is the project's.
	others = regexp.MustCompile(`(?i)^(go\.(mod|sum|work|work\.sum)|.*\.lock|.*\.lockb|.*\.lockfile|.*[-.]lock\.(json|ya?ml)|npm-shrinkwrap\.json|package\.resolved|gemfile|pipfile|.*requirements.*\.(txt|in))$`)
	// A file declares its number on a line that begins with the word, or is named for it.
	declaring = regexp.MustCompile(`(?i)^\W*\w*version`)

	comment = regexp.MustCompile(`(^|\s)#.*$`)
	setsTag = regexp.MustCompile(`git tag|refs/tags/|gh release create|tag_name|release-please|semantic-release`)
	// asksTag is a line that looks at a tag and sets none.
	asksTag  = regexp.MustCompile(`^\s*(-\s+)?if:|startsWith\(|ref_type|git tag (-l|--(list|sort|points-at|contains|merged))\b`)
	tagWord  = regexp.MustCompile(`(?i)\btag\b`)
	runsOnIt = regexp.MustCompile(`(^|[\s{,])tags:|CI_COMMIT_TAG|(if:|startsWith\().*refs/tags/|ref_type`)
)

// findRules reads the rules of a release out of the files of the tip. number is that of the last
// release, "" where none is known. What the files leave open is a choice, and the rules hold its
// recommended answer.
func (l *Leader) findRules(ctx context.Context, root string, since release.Since, number string) (release.Rules, []ReleaseChoice, error) {
	var out release.Rules
	var choices []ReleaseChoice
	names, err := l.Engine.Files.TopFiles(ctx, root, since.Tip)
	if err != nil {
		return out, nil, err
	}
	slices.Sort(names)
	read := func(name string) (string, bool) {
		// One that cannot be read, a large one among them, offers nothing.
		b, found, err := l.Engine.Files.AtCommit(ctx, root, since.Tip, name)
		return string(b), found && err == nil
	}
	var numbers, notes []string
	looked, declared := 0, false
	for _, name := range names {
		switch {
		case changelogName.MatchString(name):
			notes = append(notes, name)
		case number != "" && looked < lookedAt && !others.MatchString(name):
			looked++
			if text, ok := read(name); ok && artifacts.StandsIn(text, number) {
				numbers = append(numbers, name)
				declared = declared || declares(name, text, number)
			}
		case number == "" && slices.Contains(manifests, name):
			if text, ok := read(name); name == "VERSION" || ok && versionWord.MatchString(text) {
				numbers, declared = append(numbers, name), true
			}
		}
	}
	// Among several the first is the one recommended.
	first := func(list []string, recommended func(string) bool) {
		if at := slices.IndexFunc(list, recommended); at > 0 {
			name := list[at]
			copy(list[1:at+1], list[:at])
			list[0] = name
		}
	}
	first(numbers, func(name string) bool { return name == "VERSION" })
	first(notes, changelog.MatchString)
	file := func(id, text string, list []string) string {
		if len(list) > 1 {
			c := ReleaseChoice{ID: id, Text: text, Recommended: list[0]}
			for _, name := range list {
				c.Options = append(c.Options, ReleaseOption{name, cmp.Or(name, onlyInTag)})
			}
			choices = append(choices, c)
		}
		if len(list) == 0 {
			return ""
		}
		return list[0]
	}
	// A file that only mentions the number may have nothing to do with it.
	if len(numbers) > 0 && !declared {
		numbers = append(numbers, "")
		if len(notes) > 0 {
			first(numbers, func(name string) bool { return name == "" })
		}
	}
	out.Number = file(numberChoice, "Which file holds the number of the release?", numbers)
	out.Notes = file(notesChoice, "Which file gets the notes?", notes)

	if since.Tag.Name == "" {
		out.Tag = "vX.Y.Z by a person"
		// With the number in no file the tag is all that holds it.
		if out.Number != "" {
			choices = append(choices, ReleaseChoice{ID: tagChoice, Text: "The project has no tag yet. How is a release tagged?", Recommended: out.Tag,
				Options: []ReleaseOption{{out.Tag, "vX.Y.Z, set by a person"}, {noTag, "No tag"}}})
		}
		return out, choices, nil
	}
	person, ci := since.Tag.Prefix+"X.Y.Z by a person", since.Tag.Prefix+"X.Y.Z by CI, after the merge"
	sets, onTag, unread := l.tagsInCI(ctx, root, since.Tip, read)
	switch out.Tag = person; {
	// A workflow that both sets a tag and runs on one may only answer a person's, and one that cannot be
	// read may do anything.
	case unread || sets && onTag:
		choices = append(choices, ReleaseChoice{ID: tagChoice, Text: "Who sets the tag of a release?", Recommended: person,
			Options: []ReleaseOption{{person, "A person"}, {ci, "CI, after the merge"}}})
	case sets:
		out.Tag = ci
	}
	return out, choices, nil
}

// declares reports whether the text of a file says that the number is its version.
func declares(name, text, number string) bool {
	if base, _, _ := strings.Cut(name, "."); strings.EqualFold(base, "version") {
		return true
	}
	for line := range strings.SplitSeq(text, "\n") {
		if declaring.MatchString(line) && artifacts.StandsIn(line, number) {
			return true
		}
	}
	return false
}

// tagsInCI says of the project's CI files whether a line of them sets a tag, whether one runs on a
// tag, and whether a file of them could not be read.
func (l *Leader) tagsInCI(ctx context.Context, root, commit string, read func(string) (string, bool)) (sets, onTag, unread bool) {
	files, err := l.Engine.Files.FilesIn(ctx, root, commit, workflows)
	unread = err != nil
	files = slices.DeleteFunc(files, func(name string) bool { return path.Ext(name) != ".yml" && path.Ext(name) != ".yaml" })
	if _, found, err := l.Engine.Files.AtCommit(ctx, root, commit, gitlabCI); found || err != nil {
		files = append(files, gitlabCI)
	}
	for _, name := range files {
		text, ok := read(name)
		unread = unread || !ok
		for line := range strings.SplitSeq(text, "\n") {
			line = comment.ReplaceAllString(strings.TrimRight(line, "\r"), "")
			sets = sets || !asksTag.MatchString(line) && (setsTag.MatchString(line) || saysTag(line))
			onTag = onTag || runsOnIt.MatchString(line)
		}
	}
	return sets, onTag, unread
}

// saysTag finds "tag" as a word of its own: not the tag of an image, an option, a key or a part of a name.
func saysTag(line string) bool {
	for _, at := range tagWord.FindAllStringIndex(line, -1) {
		before, after := strings.ToLower(line[:at[0]]), line[at[1]:]
		if !strings.HasSuffix(before, "docker ") && !strings.HasSuffix(before, "-") && !strings.HasSuffix(before, ".") &&
			!strings.HasPrefix(after, "-") && !strings.HasPrefix(after, ".") && !strings.HasPrefix(after, ":") {
			return true
		}
	}
	return false
}

// chooseRules puts over the rules found the rules that stood before, nil where none did, and what a
// person picked now. open is the first choice that nothing answers, nil where all are.
func chooseRules(rules release.Rules, choices []ReleaseChoice, before *release.Rules, answers map[string]string) (release.Rules, *ReleaseChoice, error) {
	if before != nil {
		rules = *before
	}
	var open *ReleaseChoice
	answered := 0
	for i := range choices {
		c := &choices[i]
		line, value := &rules.Number, rules.Number
		switch c.ID {
		case notesChoice:
			line, value = &rules.Notes, rules.Notes
		case tagChoice:
			line, value = &rules.Tag, rules.Tag
			if value == "" {
				value = noTag
			}
		}
		if before != nil {
			// What stood before is offered also where the files no longer show it.
			if !slices.ContainsFunc(c.Options, func(o ReleaseOption) bool { return o.Value == value }) {
				label := "None"
				if c.ID == numberChoice {
					label = onlyInTag
				}
				c.Options = append(c.Options, ReleaseOption{value, cmp.Or(value, label)})
			}
			c.Recommended = value
		}
		picked, ok := answers[c.ID]
		switch {
		case ok:
			answered++
			if !slices.ContainsFunc(c.Options, func(o ReleaseOption) bool { return o.Value == picked }) {
				return rules, nil, changedSince()
			}
			if c.ID == tagChoice && picked == noTag {
				picked = ""
			}
			*line = picked
		case before == nil && open == nil:
			open = c
		}
	}
	if answered != len(answers) {
		return rules, nil, changedSince()
	}
	return rules, open, nil
}

func changedSince() error {
	return fmt.Errorf("%w: %w: the project changed since: choose again", nodes.ErrRefused, ErrReleaseRules)
}
