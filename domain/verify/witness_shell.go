package verify

// A test file of the project's tests/run.sh, by the report it writes where JIG_TEST_REPORT names:
// a row for each test, its exit code, its seconds and its name. A row has no message, so what shows
// an absent set-up is looked for in what the run printed.

import (
	"fmt"
	"strconv"
	"strings"
)

func (p *proofs) shellWay(name string, rows []row, test string) (way, string, error) {
	why, err := p.notAsked(name, rows, test)
	base, isTest := strings.CutSuffix(strings.TrimPrefix(test, "tests/"), ".t.sh")
	switch {
	case err != nil || why != "":
		return nil, why, err
	case !isTest || !strings.HasPrefix(test, "tests/") || strings.Contains(base, "/"):
		return nil, "it is no test of " + runner, nil
	case named(rows) != "" && named(rows) != runner:
		return nil, "a layer names another command for the tests of " + name, nil
	}
	set := func(cmd *Command) {
		cmd.Env = []string{"JIG_TEST_REPORT=" + ReportFile, "JIG_VERIFY_SCOPE=changed"}
		cmd.Files = map[string][]byte{"JIG_VERIFY_FILES": []byte(strings.Join(p.req.Changed, "\n") + "\n")}
		cmd.Keep = absent
	}
	m := &module{checks: p.checks}
	return p.witnessWay(test, runner, m, []string{runner, base + "::"}, set, func(done Done, _ string) (tested, bool) {
		doubt := ""
		if absent.MatchString(plain(string(done.Output) + "\n" + string(done.Kept))) {
			doubt = "the output shows a set-up that is absent"
		}
		return readSuite(done, base+"::", doubt)
	}), "", nil
}

// readSuite takes the rows of the report whose test begins with prefix. doubt is why no failure of
// this run is a proof.
func readSuite(done Done, prefix, doubt string) (found tested, readable bool) {
	const cut = "a test did not finish"
	// 3 is the runner's own word of it.
	if done.Code == 3 {
		found.unfinished = cut
		return found, true
	}
	if done.Report == nil {
		return found, false
	}
	for line := range strings.SplitSeq(string(done.Report), "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 || !strings.HasPrefix(fields[2], prefix) {
			if line != "" && len(fields) != 3 {
				found.strange = "the row " + quoted(line)
			}
			continue
		}
		code, err := strconv.Atoi(fields[0])
		switch {
		case fields[0] == "missing" || code >= 128:
			found.unfinished = cut
		case err != nil || code < 0:
			found.strange = "the row " + quoted(line)
		case code == 0:
			found.passed++
		case code == 77:
			found.skipped++
		default:
			f := failure{name: fields[2], asserted: true, doubt: doubt}
			if code == 126 || code == 127 {
				f.doubt = fmt.Sprintf("a command of it could not start, exit %d", code)
				if doubt != "" {
					f.doubt = doubt
				}
			}
			found.failures = append(found.failures, f)
		}
	}
	found.success = len(found.failures) == 0
	return found, true
}
