package release

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Tag is a tag of a project: its name and the commit it names. Prefix and Number are the two parts of
// a name that ends in X.Y.Z, such as "v" and "1.2.0".
type Tag struct{ Name, Commit, Prefix, Number string }

// Any prefix that does not end in what could belong to the number.
var numbered = regexp.MustCompile(`^(.*[^0-9.])?((?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2})$`)

// Ranked are the tags that name a number, the greatest first, and the prefixes they have. Several
// prefixes are several things released apart, and which of them a release is of is not for Reel to
// pick. As with Of, 0.0.0 is no release.
func Ranked(tags []Tag) (ranked []Tag, prefixes []string) {
	for _, tag := range tags {
		m := numbered.FindStringSubmatch(tag.Name)
		if m == nil || m[2] == "0.0.0" {
			continue
		}
		tag.Prefix, tag.Number = m[1], m[2]
		ranked = append(ranked, tag)
		prefixes = append(prefixes, tag.Prefix)
	}
	slices.SortFunc(ranked, func(a, b Tag) int {
		switch {
		case Later(b.Number, a.Number):
			return -1
		case Later(a.Number, b.Number):
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	slices.Sort(prefixes)
	return ranked, slices.Compact(prefixes)
}

// Commit is one commit of a branch as git has it.
type Commit struct {
	SHA           string
	Parents       []string
	Subject, Body string
	At            time.Time
}

// Landed is what one commit of the first-parent line brought into the branch, as its text tells it.
// Request is the number of the pull request, 0 where the text names none; Branch is "" where it names
// none, as after a squash.
type Landed struct {
	Commit, Title string
	Request       int
	Branch        string
	At            time.Time
}

var (
	githubMerge = regexp.MustCompile(`^Merge pull request #([0-9]+) from [^/\s]+/(\S+)$`)
	branchMerge = regexp.MustCompile(`^Merge (?:remote-tracking )?branch '([^']+)'`)
	// What GitHub puts after a title, and GitLab under a description.
	githubNumber = regexp.MustCompile(`[ \t]*\(#([0-9]+)\)$`)
	gitlabNumber = regexp.MustCompile(`(?m)^See merge request \S*!([0-9]+)[ \t\r]*$`)
)

// Land reads a commit. A merge commit is titled by the first line of its body, where both forges put
// the request's own title.
func Land(c Commit) Landed {
	out := Landed{Commit: c.SHA, At: c.At}
	// The forge's own word on the request comes first: a number in a title may be of anything.
	title, number := strings.TrimSpace(c.Subject), ""
	if m := gitlabNumber.FindStringSubmatch(c.Body); m != nil {
		number = m[1]
	}
	if len(c.Parents) > 1 {
		if m := githubMerge.FindStringSubmatch(title); m != nil {
			number, out.Branch = cmp.Or(number, m[1]), m[2]
		} else if m := branchMerge.FindStringSubmatch(title); m != nil {
			out.Branch = m[1]
		}
		if strings.HasPrefix(title, "Merge ") {
			title = cmp.Or(firstLine(c.Body), title)
		}
	}
	if m := githubNumber.FindStringSubmatch(title); m != nil {
		title, number = strings.TrimSuffix(title, m[0]), cmp.Or(number, m[1])
	}
	out.Title = title
	// A number too long to be one is none.
	out.Request, _ = strconv.Atoi(number)
	return out
}

// firstLine is the first line of a body that says something of the change.
func firstLine(body string) string {
	for line := range strings.SplitSeq(body, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") && !gitlabNumber.MatchString(line) {
			return line
		}
	}
	return ""
}

var trailer = regexp.MustCompile(`(?m)^Release-Notes-Through:[ \t\v\f\r]*([0-9a-fA-F]+)[ \t\v\f\r]*$`)

// Through is the commit that a message says its release notes describe, "" where it says none. It is
// read as Jig reads it.
func Through(message string) string {
	if m := trailer.FindStringSubmatch(message); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// Described is what Reel's own record says of the last release it merged: the commit its notes
// describe the branch up to and the number of its request. Zero where it has none.
type Described struct {
	Through string
	Request int
	// Sent is the commit that was sent for it, which the release's commit brought unless it was
	// squashed. Number is the release's own.
	Sent, Number string
	// Prefix is that of the tags the release was of, nil where its rules do not say: among several
	// things released apart the record counts only for its own.
	Prefix *string
}

// Evidence is how the branch itself shows that what was sent of a release is in it. A number in a
// title or a message is none: it may be of anything.
type Evidence int

const (
	// NoEvidence: the branch does not show it, which is not that it was not merged.
	NoEvidence Evidence = iota
	// ByContent: a commit has every file the sent commit changed as that one has it.
	ByContent
	// ByCommit: the sent commit is on the line, or a merge on it brought it.
	ByCommit
)

// Since is what the default branch of a project holds since its last release.
type Since struct {
	// Tip is the commit of the branch that all of it is read at.
	Tip string
	// Release is the commit of the first-parent line that brought the last release, "" when the
	// project has none yet, or when Recorded and nothing shows which commit it is.
	Release string
	// Tag is the last release's tag and Tagged when it was made; both are zero where no tag tells of
	// the release.
	Tag    Tag
	Tagged time.Time
	// Untagged says that the last release is merged and has no tag yet: Tag is that of the one before,
	// zero where there was none.
	Untagged bool
	// Recorded says that the last release is the one Reel's record tells of.
	Recorded bool
	// Prefixes are those of the numbered tags when there are several. Until one of them is chosen no
	// release is picked, and the rest is empty.
	Prefixes []string
	// Through is the commit that the notes of the last release describe, "" when the branch does not
	// say it. What was merged between the notes and the release is then not known.
	Through string
	// Commits are those of the first-parent line that no release described, newest first: after
	// Through, after Release where Through is not known, or all. The release's own commit is not one.
	Commits []Commit
}
