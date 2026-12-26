// Package report builds the fault report a person may send to Reel's issues: a closed set of fields
// and nothing a person typed or an error said (adr-20261226-a-fault-is-reported-by-the-persons-own-press).
// Reel sends nothing; the person reads the text, edits it and opens the link themself.
package report

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// Repository is where the issues are filed, as the person's browser opens it.
const Repository = "https://github.com/fapost-reel/reel"

// LinkLimit is the most characters the whole link, encoded, may have; past it the person copies the
// text instead. A browser and GitHub take far more, but a proxy and a log do not.
const LinkLimit = 6000

// Unknown stands for a value that was not given or did not have the form; Custom for a stage a
// project named itself.
const (
	Unknown = "unknown"
	Custom  = "custom"
)

// Input is everything a report is made of. It has no field for free text on purpose: what an
// error said, a path, a task's text or a key has no way in.
type Input struct {
	Reel           string
	OS             string
	Runtime        string
	RuntimeVersion string
	Stage          string
	Kind           executors.ErrorKind
}

var (
	reelForm    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(\+([0-9a-f]{7}|unknown)(\.changed)?)?$`)
	osForm      = regexp.MustCompile(`^macOS [0-9]{1,2}$`)
	versionForm = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,4}){0,3}$`)

	runtimes = []string{"claude-code", "codex", "opencode", "script", executors.Reel}
	// stages are the ids of Reel's default process file; a test holds them to it.
	stages = []string{"classify", "discover", "specify", "alternatives", "design", "analyze", "plan", "plan-check",
		"implement", "review-behaviour", "review-standards", "architecture-review", "re-review", "verify",
		"consolidate", "ship"}
	kinds = []executors.ErrorKind{executors.Configuration, executors.Authentication, executors.ProviderLimit,
		executors.Network, executors.Timeout, executors.Crash, executors.Permission, executors.MalformedOutput,
		executors.MissingArtifact, executors.Validation, executors.Cancelled, executors.Unknown}
)

// Stages is the closed list of stage ids a report may name.
func Stages() []string { return slices.Clone(stages) }

// Report is the checked form of an Input.
type Report struct {
	Reel, OS, Runtime, RuntimeVersion, Stage string
	Kind                                     executors.ErrorKind
	// Node says that the report is about a stage; without one Stage and Kind are empty.
	Node bool
}

func form(re *regexp.Regexp, s string) string {
	if re.MatchString(s) {
		return s
	}
	return Unknown
}

// Build checks every field of the input; what does not pass is Unknown (a stage, Custom).
func Build(in Input) Report {
	r := Report{
		Reel:           form(reelForm, in.Reel),
		OS:             form(osForm, in.OS),
		Runtime:        Unknown,
		RuntimeVersion: form(versionForm, in.RuntimeVersion),
		Kind:           executors.Unknown,
	}
	if slices.Contains(runtimes, in.Runtime) {
		r.Runtime = in.Runtime
	}
	if in.Stage != "" {
		r.Node, r.Stage = true, Custom
		if slices.Contains(stages, in.Stage) {
			r.Stage = in.Stage
		}
		if slices.Contains(kinds, in.Kind) {
			r.Kind = in.Kind
		}
	}
	return r
}

// Title is the title of the issue, made of the closed fields alone.
func (r Report) Title() string {
	if !r.Node {
		return "Fault report: Reel " + r.Reel
	}
	return "Fault report: " + r.Stage + " " + string(r.Kind)
}

// Text is the draft the person reads and edits.
func (r Report) Text() string {
	var b strings.Builder
	b.WriteString("Reel: " + r.Reel + "\n")
	b.WriteString("System: " + r.OS + "\n")
	if r.Node {
		b.WriteString("Runtime: " + r.Runtime + " " + r.RuntimeVersion + "\n")
		b.WriteString("Stage: " + r.Stage + "\n")
		b.WriteString("Error: " + string(r.Kind) + "\n")
	}
	b.WriteString("\nWhat happened, in your words (nothing but what you want to share):\n")
	return b.String()
}

// Link is the address that opens a new issue with the title and the text filled in. It is not ok
// when the whole link is longer than LinkLimit; the person copies the text then.
func Link(title, text string) (string, bool) {
	q := url.Values{"title": {title}, "body": {text}}
	link := Repository + "/issues/new?" + q.Encode()
	return link, len(link) <= LinkLimit
}

// Empty is the link to an empty form, for a text too long to carry.
func Empty() string { return Repository + "/issues/new" }

var pathMarkers = []string{"/Users/", "/home/", "~/", `C:\`}

// Check says what in the person's text they should look at again: a key, their home folder, their
// user name or a path. It names the kind, never the thing, and forbids nothing. The user name is
// looked for as a word, and not in the lines of the draft that Reel wrote: "claude" is a name too.
func Check(text, draft, home, user string) []string {
	var out []string
	for _, kind := range artifacts.FindSecrets([]byte(text)) {
		out = append(out, "The text looks like it holds a key ("+kind+").")
	}
	if len(home) > 1 && strings.Contains(text, home) {
		out = append(out, "The text holds your home folder.")
	}
	if len(user) >= 3 && holdsWord(added(text, draft), user) {
		out = append(out, "The text holds your user name.")
	}
	for _, m := range pathMarkers {
		if strings.Contains(text, m) {
			out = append(out, "The text holds something that looks like a path.")
			break
		}
	}
	return out
}

// added is the text without the lines the draft holds word for word.
func added(text, draft string) string {
	own := strings.Split(draft, "\n")
	return strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		return slices.Contains(own, line)
	}), "\n")
}

// holdsWord says whether the word stands in the text with no letter or digit against it.
func holdsWord(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(word)
	part := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !part(before) && !part(after) {
			return true
		}
		from = end
	}
}
