package attach

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Limit is one thing that will not work in a project, or that could not be learned, in words for the person.
type Limit struct {
	// What is the thing, Why what happens with it and Way what to do about it.
	What, Why, Way string
	// Unknown says that nobody could tell: never that all is well.
	Unknown bool
}

// Facts are what the git of a folder says of what Reel does not carry. With none nothing is said.
type Facts struct {
	// Lacking says that the clone has only a part of the objects its history names.
	Lacking bool
	// Modules are the folders of submodules, Large the files Git LFS keeps elsewhere.
	Modules, Large []string
	// History is what the objects of the commit and all before it take, in bytes, 0 where that is not worth a word. AtMost
	// says that they were not counted to the end, and it is what the whole repository takes.
	History int64
	AtMost  bool
	// Unchecked says that the project names no profile with checks. Unrun are those Reel runs none of, and Broken those
	// that end a run at its checks.
	Unchecked     bool
	Unrun, Broken []string
	// Maps are the maps of the tests that Reel cannot read, which ends a run at its checks too.
	Maps []string
}

// Limits are the facts as a person reads them, the worst first.
func (f Facts) Limits() []Limit {
	var out []Limit
	if len(f.Broken) > 0 {
		out = append(out, Limit{What: "Runs that change code",
			Why: "Such a run stops at its checks: what .ai/profiles should hold for " + some(f.Broken) + " is missing or cannot be used.",
			Way: "Put it right, or take what needs it out of profiles in .ai/config.yaml."})
	}
	if len(f.Maps) > 0 {
		out = append(out, Limit{What: "Runs that change code",
			Why: "Such a run stops at its checks: Reel cannot read " + some(f.Maps) + ", which says what tests a change needs.",
			Way: "Put it right: each line is a path and then its tests, `-` or `ALL`."})
	}
	if f.Lacking {
		out = append(out, Limit{What: "Runs of the autopilot",
			Why: "This folder was cloned with --filter and lacks a part of its history. Such a run copies the history from here, and Reel downloads nothing into your folder.",
			Way: "Clone the repository anew without --filter and connect that folder."})
	}
	if len(f.Modules) > 0 {
		out = append(out, Limit{What: "Submodules",
			Why: "A run of the autopilot finds an empty folder in place of " + some(f.Modules) + ".",
			Way: "Start a task that needs them yourself: that run works in your folder."})
	}
	if len(f.Large) > 0 {
		out = append(out, Limit{What: "Files in Git LFS",
			Why: "A run of the autopilot finds a few lines that name the file in place of " + some(f.Large) + ". Such a file that any run changes goes into git whole, past LFS.",
			Way: "Change these files yourself."})
	}
	if len(f.Broken)+len(f.Maps) == 0 && (f.Unchecked || len(f.Unrun) > 0) {
		why := "Reel has no checks to run here."
		way := "Add a check profile that Reel runs, or one with a verify.sh of its own: its folder in .ai/profiles and its name under profiles in .ai/config.yaml."
		if !f.Unchecked {
			why = "Reel does not run the checks of " + some(f.Unrun) + "."
			way = "Give each a verify.sh of its own in .ai/profiles, or take it out of profiles in .ai/config.yaml and name one that Reel runs."
		}
		out = append(out, Limit{What: "Merging by itself",
			Why: why + " It asks you before each merge. Only the autopilot without stops merges such work unasked, once its checks on the server have passed.",
			Way: way})
	}
	if f.History > 0 {
		takes := "takes "
		if f.AtMost {
			takes = "takes up to "
		}
		out = append(out, Limit{What: "A quick start of a run",
			Why: "The history " + takes + gigabytes(f.History) + ", and each run of the autopilot copies all of it.",
			Way: "Keep that much of the disk free for each."})
	}
	return out
}

// some are the names as a sentence has them: two, and how many more there are.
func some(names []string) string {
	shown := slices.Clone(names[:min(len(names), 2)])
	for i, name := range shown {
		// A name of a project's file is anybody's text: what would break the line is written out.
		if strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
			shown[i] = strconv.Quote(name)
		}
	}
	if more := len(names) - len(shown); more > 0 {
		return strings.Join(shown, ", ") + fmt.Sprintf(" and %d more", more)
	}
	return strings.Join(shown, " and ")
}

func gigabytes(bytes int64) string {
	return strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 1, 64) + " GB"
}
