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
	// Settled says that the files leave no doubt, so that nobody is asked before the start.
	Settled bool
}

const (
	numberChoice, notesChoice, tagChoice = "number", "notes", "tag"
	noTag, onlyInTag, noNotes            = "none", "Only in the tag", "None"
	workflows, gitlabCI                  = ".github/workflows", ".gitlab-ci.yml"
)

const (
	raisedAsBefore = "As in the earlier releases and their notes: what raised a part of the number there raises it here."
	raisedAsUsual  = "A break raises the first part of the number, something new the middle one, a fix the last."
)

// Parts the patterns below share.
const (
	// begins is the start of a command, and byTool a tool that tags each release by itself.
	begins    = `^[\s-]*(run:\s*)?((if|then|else|do|!)\s+)*`
	byTool    = `release-cli create|/release-action@|release-please|semantic-release`
	handsOver = `git (push|update-ref)\b`
	// comparesTag is a ref held against those of tags; what follows a colon is a list of YAML and no test.
	comparesTag = `(^|[^:\s])\s*\[\[? .*refs/tags/|(=~|[!=]=|#)\s*["']?\^?refs/tags/|refs/tags/[^\s"']*\*|(?i:ref_type)`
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
	others = regexp.MustCompile(`(?i)^(go\.(mod|sum|work|work\.sum)|.*\.lock|.*\.lockb|.*\.lockfile|.*\.lock\.hcl|.*\.tf|.*[-.]lock\.(json|ya?ml)|npm-shrinkwrap\.json|package\.resolved|gemfile|pipfile|.*requirements.*\.(txt|in))$`)
	// A file declares its number on a line that begins with the word alone, or is named for it. The word
	// elsewhere on the line, or in a longer name, may be of another program.
	declaring = regexp.MustCompile(`(?i)^\W*(__)?version(__)?\b`)
	likely    = regexp.MustCompile(`(?i)version`)
	dotted    = regexp.MustCompile(`\d+(\.\d+)+`)
	// prose tells of a version and declares none.
	prose = regexp.MustCompile(`(?i)^readme|\.(md|rst|adoc)$`)

	// comment ends a line, except within a quoted text, which is whole.
	comment = regexp.MustCompile(`'[^']*'|"[^"]*"|(^|\s)#.*$`)
	// A line of CI is judged by its commands, without the expressions the forge puts values in for.
	expression = regexp.MustCompile(`\$\{\{.*?\}\}`)
	condition  = regexp.MustCompile(`^\s*(-\s+)?if:`)
	// inside is a command whose answer another one takes, and between what parts two; a quoted text is whole.
	inside  = regexp.MustCompile("\\$\\([^()]*\\)|`[^`]*`")
	between = regexp.MustCompile(`'[^']*'|"[^"]*"|\|\|?|&&|;`)
	// quoted is a value of YAML in quotes of its own, which the shell does not see.
	quoted = regexp.MustCompile(`^(\s*(?:-\s+)?(?:\w+:\s+)?)(?:'(.*)'|"(.*)")\s*$`)
	// searches is a command that only reads a text, and prints one that says or hands it on.
	searches = regexp.MustCompile(begins + `(grep|sed)\b`)
	prints   = regexp.MustCompile(begins + `(echo|printf)\b`)
	setsTag  = regexp.MustCompile(byTool + `|git tag\b|` + handsOver + `.*refs/tags/|(gh|glab) release create|(^|[^.\w])tag_name\b`)
	tools    = regexp.MustCompile(byTool)
	// pushes sends the tags it names, also all of a pattern.
	pushes = regexp.MustCompile(handsOver)
	// mayTag is what goes with tags and may set one.
	mayTag = regexp.MustCompile(`refs/tags/|git push\b.*--(follow-)?tags\b|uses:.*/([\w-]*-)?(auto)?tag(s|ger|ging)?(-[\w-]*)?(\.ya?ml)?(@|\s*$)|\btag[\w-]*\.(sh|bash|py|rb|pl|[mc]?[jt]s)\b|` +
		`lerna (version|publish)|changeset|cargo[ -]release|(npm|yarn|pnpm) version\b|standard-version|release-it\b|bump-?my-?version|bump2?version`)
	// nameOfTag takes the name a command gives its tag; texts is what else goes to such a command.
	nameOfTag = regexp.MustCompile(`(?:(?:git tag|(?:gh|glab) release create)(?:\s+-\S+)*\s+|refs/tags/|tag_name[\\"']*\s*[:=\s]\s*)[\\"']*([^-\s\\"'][^\s\\"']*)`)
	texts     = regexp.MustCompile(`\s(-[a-zA-Z]*[mFutnR]|--(message|file|local-user|title|notes|notes-file|target|repo))[\s=]+("[^"]*"|'[^']*'|\S+)`)
	deletes   = regexp.MustCompile(`git tag(\s+-\S+)*\s+(-d|--delete)\b|` + handsOver + `.*\s((-d|--delete)\b|["']?:refs/tags/)`)
	ofImage   = regexp.MustCompile(`docker (buildx?|push|pull|tag)\b`)
	// asksTag is what looks at a tag and sets none: all tags of a pattern are never set.
	asksTag = regexp.MustCompile(`startsWith\(|git (rev-parse|ls-remote|show-ref)\b|git tag (-[lv]|--(list|sort|points-at|contains|merged|verify))\b|` + comparesTag)
	tagWord = regexp.MustCompile(`(?i)\btag\b`)
	// runsOnIt is a tag, or a release a person publishes, that CI waits for.
	runsOnIt = regexp.MustCompile(`(^|[\s{,])tags:|CI_COMMIT_TAG|(if:|startsWith\().*refs/tags/|types:.*\b(published|(pre)?released)\b|^\s*-\s+(published|(pre)?released)\s*$|^["']?on["']?:.*\brelease\b|` + comparesTag)
)

// How sure a file is the one that holds the project's number.
const (
	mentions = iota + 1
	mayDeclare
	declares
	isNamedForIt
)

// findRules reads the rules of a release out of the files of the tip. number is that of the last
// release, "" where none is known. Each line is a choice with its ready answers, settled where the files
// leave no doubt, and the rules hold the recommended ones.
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
	looked, sure := 0, map[string]int{}
	for _, name := range names {
		switch {
		case changelogName.MatchString(name):
			notes = append(notes, name)
		case number != "" && looked < lookedAt && !others.MatchString(name):
			looked++
			if text, ok := read(name); ok && artifacts.StandsIn(text, number) {
				numbers = append(numbers, name)
				sure[name] = sureOf(name, text, number)
			}
		case number == "" && slices.Contains(manifests, name):
			if text, ok := read(name); name == "VERSION" || ok && versionWord.MatchString(text) {
				numbers, sure[name] = append(numbers, name), sureOf(name, text, "")
			}
		}
	}
	// Among several the surest is the one recommended, and a manifest among equals.
	rank := func(name string) int {
		if at := slices.Index(manifests, name); at >= 0 {
			return at
		}
		return len(manifests)
	}
	slices.SortStableFunc(numbers, func(a, b string) int {
		return cmp.Or(cmp.Compare(sure[b], sure[a]), cmp.Compare(rank(a), rank(b)))
	})
	if at := slices.IndexFunc(notes, changelog.MatchString); at > 0 {
		notes = slices.Insert(slices.Delete(slices.Clone(notes), at, at+1), 0, notes[at])
	}
	// A file that only mentions the number may have nothing to do with it.
	settled := len(numbers) == 0 || len(numbers) == 1 && sure[numbers[0]] >= declares
	tagFirst := len(numbers) == 0 || sure[numbers[0]] == mentions && len(notes) > 0
	file := func(id, text, none string, list []string, settled, noneFirst bool) string {
		c := ReleaseChoice{ID: id, Text: text, Settled: settled}
		for _, name := range list {
			c.Options = append(c.Options, ReleaseOption{name, name})
		}
		at := len(list)
		if noneFirst {
			at = 0
		}
		c.Options = slices.Insert(c.Options, at, ReleaseOption{"", none})
		c.Recommended = c.Options[0].Value
		choices = append(choices, c)
		return c.Recommended
	}
	out.Number = file(numberChoice, "Which file holds the number of the release?", onlyInTag, numbers, settled, tagFirst)
	out.Notes = file(notesChoice, "Which file gets the notes?", noNotes, notes, len(notes) < 2, len(notes) == 0)

	const person, ci = "X.Y.Z by a person", "X.Y.Z by CI, after the merge"
	if since.Tag.Name == "" {
		out.Tag = "v" + person
		// With the number in no file the tag is all that holds it.
		choices = append(choices, ReleaseChoice{ID: tagChoice, Text: "The project has no tag yet. How is a release tagged?", Recommended: out.Tag, Settled: out.Number == "",
			Options: []ReleaseOption{{"v" + person, "vX.Y.Z, set by a person"}, {person, "X.Y.Z, set by a person"}, {"v" + ci, "vX.Y.Z, set by CI after the merge"}, {ci, "X.Y.Z, set by CI after the merge"}, {noTag, "No tag"}}})
		return out, choices, nil
	}
	sets, onTag, unclear := l.tagsInCI(ctx, root, since.Tip, read)
	// A workflow that both sets a tag and runs on one may only answer a person's.
	open := unclear || sets && onTag
	out.Tag = since.Tag.Prefix + person
	if sets && !open {
		out.Tag = since.Tag.Prefix + ci
	}
	choices = append(choices, ReleaseChoice{ID: tagChoice, Text: "Who sets the tag of a release?", Recommended: out.Tag, Settled: !open,
		Options: []ReleaseOption{{since.Tag.Prefix + person, "A person"}, {since.Tag.Prefix + ci, "CI, after the merge"}, {noTag, "No tag"}}})
	return out, choices, nil
}

// sureOf says how sure it is that a file with the number holds it as the project's own. With no number
// known, "", it is the first one the file declares.
func sureOf(name, text, number string) int {
	if base, _, _ := strings.Cut(name, "."); strings.EqualFold(base, "version") {
		return isNamedForIt
	}
	sure, other := mentions, false
	for line := range strings.SplitSeq(text, "\n") {
		declared := declaring.MatchString(line)
		if declared && number == "" {
			number = dotted.FindString(line)
		}
		switch {
		case !likely.MatchString(line):
		case !artifacts.StandsIn(line, number):
			other = other || declared && dotted.MatchString(line)
		case declared && number != "" && !prose.MatchString(name):
			sure = declares
		default:
			sure = max(sure, mayDeclare)
		}
	}
	// Of two numbers declared one is of another program, and which one the file does not say.
	if other {
		return min(sure, mayDeclare)
	}
	return sure
}

// tagsInCI says of the project's CI files whether a command of them sets a tag, whether one runs on a
// tag, and whether that is unclear: a file could not be read, or no more than a mention of a tag is there.
func (l *Leader) tagsInCI(ctx context.Context, root, commit string, read func(string) (string, bool)) (sets, onTag, unclear bool) {
	files, err := l.Engine.Files.FilesIn(ctx, root, commit, workflows)
	unread, mentioned := err != nil, false
	files = slices.DeleteFunc(files, func(name string) bool { return path.Ext(name) != ".yml" && path.Ext(name) != ".yaml" })
	if _, found, err := l.Engine.Files.AtCommit(ctx, root, commit, gitlabCI); found || err != nil {
		files = append(files, gitlabCI)
	}
	for _, name := range files {
		text, ok := read(name)
		unread = unread || !ok
		for _, line := range linesOf(text) {
			onTag = onTag || runsOnIt.MatchString(line)
			if condition.MatchString(line) {
				continue
			}
			for _, command := range commandsOf(expression.ReplaceAllString(line, "_")) {
				if searches.MatchString(command) {
					continue
				}
				// What is no known look at a tag may set one: it is settled by what sets it, or else asked.
				rest := command
				if !pushes.MatchString(command) {
					rest = asksTag.ReplaceAllString(command, "")
				}
				does, says := setsTag.MatchString(rest), prints.MatchString(command)
				sets = sets || does && !says && tagsRelease(rest)
				mentioned = mentioned || does || says && strings.Contains(rest, "refs/tags/") ||
					rest == command && (!says || strings.Contains(command, ">")) && (mayTag.MatchString(command) || saysTag(command))
			}
		}
	}
	return sets, onTag, unread || mentioned && !sets
}

// linesOf are the lines of a CI file without their comments. What stands deeper than a condition goes on
// with it, and what follows a backslash with the line before, so it is of its line.
func linesOf(text string) (out []string) {
	deep, goesOn := -1, false
	for line := range strings.SplitSeq(text, "\n") {
		line = comment.ReplaceAllStringFunc(strings.TrimRight(line, "\r"), func(s string) string {
			if s[0] == '\'' || s[0] == '"' {
				return s
			}
			return ""
		})
		at := len(line) - len(strings.TrimLeft(line, " "))
		joins := goesOn || deep >= 0 && (at > deep || at == len(line))
		if line, goesOn = strings.CutSuffix(line, "\\"); joins {
			out[len(out)-1] += " " + line
			continue
		}
		deep = -1
		if condition.MatchString(line) {
			deep = strings.Index(line, "if:")
		}
		out = append(out, line)
	}
	for i := range out {
		out[i] = quoted.ReplaceAllString(out[i], "$1$2$3")
	}
	return out
}

// commandsOf are the commands of a line, each that stands inside another one apart.
func commandsOf(line string) (out []string) {
	for at := inside.FindStringIndex(line); at != nil; at = inside.FindStringIndex(line) {
		out = append(out, commandsOf(strings.Trim(line[at[0]:at[1]], "$()`"))...)
		line = line[:at[0]] + "_" + line[at[1]:]
	}
	from := 0
	for _, at := range between.FindAllStringIndex(line, -1) {
		if c := line[at[0]]; c != '\'' && c != '"' {
			out, from = append(out, line[from:at[0]]), at[1]
		}
	}
	return append(out, line[from:])
}

// tagsRelease says of a command that sets a tag whether it may be that of each release: the name is made
// anew each time. One of its own name, such as nightly or v1, one not on the line and one taken away are not.
func tagsRelease(command string) bool {
	if tools.MatchString(command) {
		return true
	}
	name := nameOfTag.FindStringSubmatch(texts.ReplaceAllString(command, ""))
	return name != nil && strings.ContainsAny(name[1], "$_") && !deletes.MatchString(command)
}

// saysTag finds "tag" as a word of its own: not the tag of an image, an option, a key or a part of a name.
func saysTag(line string) bool {
	if ofImage.MatchString(line) {
		return false
	}
	for _, at := range tagWord.FindAllStringIndex(line, -1) {
		before, after := strings.ToLower(line[:at[0]]), line[at[1]:]
		if !strings.HasSuffix(before, "-") && !strings.HasSuffix(before, ".") &&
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
				c.Options = append(c.Options, ReleaseOption{value, value})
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
		case before == nil && open == nil && !c.Settled:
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
