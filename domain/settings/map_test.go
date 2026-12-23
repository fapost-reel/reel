package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The map of the settings is a table of every key of Jig's config files and of every setting of
// Reel. A new key after an upgrade of Jig, or a new setting, fails here until its row is written.

const (
	mapFile     = ".ai/knowledge/conventions/settings-map.md"
	jigHeading  = "## Jig's keys"
	ownHeading  = "## Settings Jig has no key for"
	noSetting   = "—"
	jigColumns  = 4
	ownColumns  = 3
	jigAnswers  = time.Minute
	projectRoot = "../.."
)

// ownerKept reports whether a decision fits whose the setting is: what Reel changes or reads is in
// the team's file, and what is its own is not.
func ownerKept(decision string, owner Owner) bool {
	return (decision == "Own") != (owner == OfTeam)
}

// kept says of each decision whether a setting of Reel answers for such a key.
var kept = map[string]bool{"Changes": true, "Reads": true, "Own": true, "Later": false, "Not needed": false}

// tableUnder gives the cells of the rows of the table under a heading, without its head.
func tableUnder(doc, heading string, columns int) (rows [][]string, faults []string) {
	inside, lines := false, 0
	for line := range strings.SplitSeq(doc, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			inside = line == heading
			continue
		}
		if !inside || !strings.HasPrefix(line, "|") {
			continue
		}
		// The first two lines of a table are its head and the rule under it.
		if lines++; lines <= 2 {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != columns {
			faults = append(faults, fmt.Sprintf("a row under %q has %d cells and not %d: %s", heading, len(cells), columns, line))
			continue
		}
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		faults = append(faults, fmt.Sprintf("%s has no table under %q", mapFile, heading))
	}
	return rows, faults
}

// mapFaults says where the map, Jig's keys and Reel's settings disagree, and what to write where.
func mapFaults(doc string, keys []string, all []Setting) []string {
	jig, faults := tableUnder(doc, jigHeading, jigColumns)
	own, more := tableUnder(doc, ownHeading, ownColumns)
	faults = append(faults, more...)
	fault := func(format string, args ...any) { faults = append(faults, fmt.Sprintf(format, args...)) }

	settings := map[string]Setting{}
	for _, s := range all {
		settings[s.Name] = s
	}
	// rowsOf counts the rows of a key; answers is the setting a key's row names.
	rowsOf, answers, named := map[string]int{}, map[string]string{}, map[string]bool{}
	for _, r := range jig {
		key, decision, name := r[0], r[1], r[2]
		rowsOf[key]++
		if !slices.Contains(keys, key) {
			fault("%q under %q is no key of this Jig: remove its row from %s, or correct the key", key, jigHeading, mapFile)
		}
		keeps, known := kept[decision]
		switch {
		case !known:
			fault("the row of %s decides %q; a decision is one of: Changes, Reads, Own, Later, Not needed", key, decision)
		case !keeps && name != noSetting:
			fault("the row of %s decides %q and names the setting %q: write %s there, or change the decision", key, decision, name, noSetting)
		case keeps:
			answers[key], named[name] = name, true
			if s, ok := settings[name]; !ok {
				fault("the row of %s names the setting %q, which settings.All() has not: name the setting that answers for the key", key, name)
			} else if !ownerKept(decision, s.Owner) {
				fault("the row of %s decides %q, and the setting %s is of the %s: Changes and Reads are for a team's setting, Own for the others", key, decision, name, s.Owner)
			} else if !slices.Contains(s.Keys, key) {
				fault("the row of %s names the setting %q, whose Keys in domain/settings/settings.go lack it: add the key there or correct the row", key, name)
			}
		}
	}
	for _, key := range keys {
		switch n := rowsOf[key]; {
		case n == 0:
			fault("the key %s of Jig has no row: add one to the table under %q in %s with a decision and what Reel does", key, jigHeading, mapFile)
		case n > 1:
			fault("the key %s has %d rows under %q in %s: keep one", key, n, jigHeading, mapFile)
		}
	}
	ownRows := map[string]int{}
	for _, r := range own {
		name := r[0]
		ownRows[name]++
		named[name] = true
		switch s, ok := settings[name]; {
		case !ok:
			fault("%q under %q is no setting of settings.All(): remove its row or correct the name", name, ownHeading)
		case len(s.Keys) > 0:
			fault("the setting %s answers for %s, so it belongs to the rows of those keys and not under %q", name, strings.Join(s.Keys, ", "), ownHeading)
		case r[1] != string(s.Owner):
			fault("the row of the setting %s under %q says its owner is %q, and it is %q", name, ownHeading, r[1], s.Owner)
		case ownRows[name] == 2:
			fault("the setting %s has more than one row under %q: keep one", name, ownHeading)
		}
	}
	for _, s := range all {
		if !named[s.Name] {
			where := fmt.Sprintf("the table under %q", ownHeading)
			if len(s.Keys) > 0 {
				where = "the rows of " + strings.Join(s.Keys, ", ")
			}
			fault("the setting %s has no row: name it in %s in %s", s.Name, where, mapFile)
		}
		for _, key := range s.Keys {
			if answers[key] != s.Name {
				fault("the setting %s answers for %s, and no row of that key that decides Changes, Reads or Own names it: correct the row in %s or the Keys in domain/settings/settings.go", s.Name, key, mapFile)
			}
		}
	}
	return faults
}

// jigKeys asks the project's own Jig which keys it reads. Only the names are taken: the values are
// those of whoever runs the test, and must not reach a log.
func jigKeys(t *testing.T) []string {
	t.Helper()
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	// Go's cache of test results knows the files the test reads, not those Jig reads: reading the
	// version has an upgrade of Jig run the test again.
	if _, err := os.ReadFile(filepath.Join(root, ".ai/scripts/VERSION")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), jigAnswers)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(root, ".ai/scripts/jig"), "config", "keys", "--json")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		said := ""
		if errors.As(err, &exit) {
			said = string(exit.Stderr)
		}
		t.Fatalf("`jig config keys --json` failed (it needs Node, as jig verify does): %v\n%s", err, said)
	}
	var answer struct {
		Data struct {
			Keys []struct {
				Key string `json:"key"`
			} `json:"keys"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("`jig config keys --json` gave no JSON: %v", err)
	}
	var keys []string
	for _, k := range answer.Data.Keys {
		keys = append(keys, k.Key)
	}
	if len(keys) == 0 {
		t.Fatal("`jig config keys --json` named no key")
	}
	return keys
}

func TestEverySettingHasARow(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(projectRoot, mapFile))
	if err != nil {
		t.Fatalf("the map of the settings cannot be read: %v", err)
	}
	for _, fault := range mapFaults(string(doc), jigKeys(t), All()) {
		t.Error(fault)
	}
}

func TestTheMapCheckFindsPlantedFaults(t *testing.T) {
	keys := []string{"a.kept", "a.later"}
	all := []Setting{{Name: "kept", Owner: OfProject, Keys: []string{"a.kept"}}, {Name: "mine", Owner: OfMachine}}
	table := func(jig, own []string) string {
		return jigHeading + "\n\n| k | d | s | w |\n|---|---|---|---|\n" + strings.Join(jig, "\n") +
			"\n\n" + ownHeading + "\n\n| s | o | w |\n|---|---|---|\n" + strings.Join(own, "\n") + "\n"
	}
	keptRow, laterRow, mine := "| `a.kept` | Own | `kept` | x |", "| `a.later` | Later | — | x |", "| `mine` | machine | x |"
	if got := mapFaults(table([]string{keptRow, laterRow}, []string{mine}), keys, all); len(got) != 0 {
		t.Fatalf("a true map has faults: %q", got)
	}
	for name, planted := range map[string]struct {
		jig, own []string
		keys     []string
		all      []Setting
		want     string
	}{
		"a removed row":      {jig: []string{keptRow}, want: "the key a.later of Jig has no row"},
		"a new key of Jig":   {keys: append(slices.Clone(keys), "a.new"), want: "the key a.new of Jig has no row"},
		"a row too many":     {jig: []string{keptRow, laterRow, "| `a.gone` | Later | — | x |"}, want: `"a.gone" under`},
		"a row twice":        {jig: []string{keptRow, laterRow, laterRow}, want: "a.later has 2 rows"},
		"an extra setting":   {all: append(slices.Clone(all), Setting{Name: "extra"}), want: "the setting extra has no row"},
		"an unknown word":    {jig: []string{keptRow, "| `a.later` | Soon | — | x |"}, want: `decides "Soon"`},
		"a key not answered": {jig: []string{"| `a.kept` | Later | — | x |", laterRow}, want: "the setting kept answers for a.kept"},
		"a key not owned":    {jig: []string{keptRow, "| `a.later` | Own | `kept` | x |"}, want: "lack it"},
		"a wrong decision":   {jig: []string{"| `a.kept` | Reads | `kept` | x |", laterRow}, want: "is of the project"},
		"a wrong owner":      {own: []string{"| `mine` | team | x |"}, want: "says its owner is"},
		"an own row gone":    {own: []string{"| `other` | machine | x |"}, want: "the setting mine has no row"},
	} {
		if planted.jig == nil {
			planted.jig = []string{keptRow, laterRow}
		}
		if planted.own == nil {
			planted.own = []string{mine}
		}
		if planted.keys == nil {
			planted.keys = keys
		}
		if planted.all == nil {
			planted.all = all
		}
		got := mapFaults(table(planted.jig, planted.own), planted.keys, planted.all)
		if !slices.ContainsFunc(got, func(f string) bool { return strings.Contains(f, planted.want) }) {
			t.Errorf("%s: faults = %q, want one with %q", name, got, planted.want)
		}
	}
}
