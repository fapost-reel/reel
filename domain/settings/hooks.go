package settings

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Gates are the moments the team's scripts guard, in the order a run comes to them. Each has its
// list in hooks.<gate>.
var Gates = []string{"ready", "consolidate", "ship"}

// Scripts are the project's scripts of a gate.
func (t Team) Scripts(gate string) []string {
	var list []string
	switch gate {
	case "ready":
		list = t.HooksReady
	case "consolidate":
		list = t.HooksConsolidate
	case "ship":
		list = t.HooksShip
	}
	return slices.DeleteFunc(slices.Clone(list), func(p string) bool { return p == "" })
}

// HasHooks reports whether the project has a script at any gate.
func (t Team) HasHooks() bool { return len(t.AllScripts()) > 0 }

// AllScripts are the scripts of every gate.
func (t Team) AllScripts() []string {
	var all []string
	for _, gate := range Gates {
		all = append(all, t.Scripts(gate)...)
	}
	return all
}

// hookLimit is what bounds one script when hooks.timeout sets nothing, as in Jig.
const hookLimit = 5 * time.Minute

// HookTimeout is what bounds one script, 0 for no limit, as hooks.timeout writes it. note says that
// the value was not read.
func (t Team) HookTimeout() (limit time.Duration, shown, note string) {
	if t.HooksTimeout == "" {
		return hookLimit, "5m", ""
	}
	if d, ok := jigformat.Duration(t.HooksTimeout); ok {
		return d, t.HooksTimeout, ""
	}
	return hookLimit, "5m", "hooks.timeout " + t.HooksTimeout + " is not a duration; using 5m"
}

var drive = regexp.MustCompile(`^[A-Za-z]:`)

// HookProblem says why no script can be run by the path, "" when it may. That the file is there is
// for the gate, which has the tree.
func HookProblem(path string) string {
	switch {
	case strings.HasPrefix(path, "/") || drive.MatchString(path):
		return "is absolute"
	case path == ".." || strings.HasPrefix(path, "../") || strings.HasSuffix(path, "/..") || strings.Contains(path, "/../"):
		return "leaves the project"
	}
	return ""
}
