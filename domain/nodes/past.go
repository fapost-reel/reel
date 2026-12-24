package nodes

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// What review found before in the files a stage is about, as Jig's "finding:" lines name it.

// How many are named for one file and in one request, how old one may be and still be named, in
// days, and how long its summary may be, the ellipsis of a cut one included. They are Jig's.
const (
	pastPerFile  = 3
	pastPerStage = 10
	pastDays     = 90
	pastSummary  = 160
)

// checksPast are the stages whose texts ask to check each past finding.
var checksPast = []string{"analyze", "discover", "plan", "implement"}

const pastSection = "## Past findings\n\nWhat reviews of other tasks found in these files. Each is a risk to weigh here, not an order.\n\n%s\n\n"

// pastFinding is a finding of another task.
type pastFinding struct {
	task, id string
	jigformat.LedgerState
}

var placeLine = regexp.MustCompile(`:\d+(?:[:-]\d+)?$`)

// plainPath is a place or a file as it is compared: "/" between the parts and no leading "./".
func plainPath(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimLeft(p[2:], "/")
	}
	return p
}

// past are the lines of a stage request about the files, and which findings they name. It takes
// every task of the project but this one: those of Reel's records and the rows of the task folders'
// ledgers, a finding that stands in both as its file says it. A dismissed one, a P3, one older than
// 90 days and one with no date or place are left out. The worst and the newest come first. A folder
// that cannot be read is skipped.
func (e *Engine) past(ctx context.Context, p Project, task string, files []string) (lines, named []string, err error) {
	if len(files) == 0 {
		return nil, nil, nil
	}
	var rows []Finding
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		rows, err = tx.Findings(p.ID, "")
		return err
	}); err != nil {
		return nil, nil, err
	}
	ledgers, err := e.Tasks.Ledgers(p.Path)
	if err != nil {
		ledgers = nil
	}
	var all []pastFinding
	inFile := map[string]map[[4]string]bool{}
	for other, list := range ledgers {
		inFile[other] = map[[4]string]bool{}
		for _, row := range list {
			inFile[other][row.Identity()] = true
			all = append(all, pastFinding{other, row.ID, row.LedgerState})
		}
	}
	tasks := map[string][]Finding{}
	for _, row := range rows {
		tasks[row.Task] = append(tasks[row.Task], row)
	}
	for _, other := range slices.Sorted(maps.Keys(tasks)) {
		for _, f := range ledgerFindings(tasks[other], 0) {
			if !slices.ContainsFunc(f.States, func(s jigformat.LedgerState) bool { return inFile[other][s.Identity()] }) {
				all = append(all, pastFinding{other, f.ID, f.States[len(f.States)-1]})
			}
		}
	}

	wanted := map[string]bool{}
	for _, f := range files {
		wanted[plainPath(f)] = true
	}
	today, _ := time.Parse(time.DateOnly, e.Now().Local().Format(time.DateOnly))
	severities := []string{"P0", "P1", "P2"}
	all = slices.DeleteFunc(all, func(f pastFinding) bool {
		date, err := time.Parse(time.DateOnly, f.Date[:min(len(f.Date), len(time.DateOnly))])
		return f.task == task || f.id == "" || f.Status == string(FindingDismissed) || !slices.Contains(severities, f.Severity) ||
			err != nil || today.Sub(date) > pastDays*24*time.Hour || f.Where == "-" || !wanted[plainPath(placeLine.ReplaceAllString(f.Where, ""))]
	})
	slices.SortFunc(all, func(a, b pastFinding) int {
		return cmp.Or(strings.Compare(a.Severity, b.Severity), strings.Compare(b.Date, a.Date),
			strings.Compare(a.task, b.task), strings.Compare(a.id, b.id))
	})
	perFile := map[string]int{}
	for _, f := range all {
		file := plainPath(placeLine.ReplaceAllString(f.Where, ""))
		if perFile[file] >= pastPerFile || len(named) >= pastPerStage {
			continue
		}
		perFile[file]++
		// Another task's words stay one line.
		summary := []rune(oneLine(f.Summary))
		if len(summary) > pastSummary {
			summary = append(summary[:pastSummary-1], '…')
		}
		lines = append(lines, fmt.Sprintf("finding:   %s %s  %s  [%s %s, %s]",
			f.Severity, oneLine(strings.ReplaceAll(f.Where, `\`, "/")), string(summary), f.task, f.id, f.Date))
		named = append(named, f.task+" "+f.id)
	}
	if more := len(all) - len(named); more > 0 {
		lines = append(lines, fmt.Sprintf("finding:   %d more not shown", more))
	}
	return lines, named, nil
}
