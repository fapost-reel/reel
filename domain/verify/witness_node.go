package verify

// A test file of jest or vitest, by the JSON report that both write in one form.

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// assertion is how the message of a failed assertion of the two begins. Any other error may be a
// helper or a set-up file that misses what was put back.
var assertion = regexp.MustCompile(`^(AssertionError|(Error: )?expect\(|TestingLibraryElementError|assert(\.\w+)*\(received)`)

func (p *proofs) nodeWay(name string, rows []row, test string) (way, string, error) {
	why, err := p.notAsked(name, rows, test)
	switch {
	case err != nil || why != "":
		return nil, why, err
	case !isSource(test):
		return nil, "it is no test file of JavaScript", nil
	case named(rows) != "":
		return nil, "a layer names another command for the tests of " + name, nil
	case p.files["package.json"]:
		return nil, "package.json is a link, which is not read", nil
	}
	manifest, err := p.read("package.json")
	if err != nil {
		return nil, "", err
	}
	runner := testRunner(manifest)
	args := []string{"node_modules/.bin/" + runner}
	switch runner {
	case "jest":
		// --no-watchman: its socket is closed to a node.
		args = append(args, "--runTestsByPath", argument(test), "--no-watchman", "--json", "--outputFile="+ReportFile)
	case "vitest":
		args = append(args, "run", argument(test), "--reporter=default", "--reporter=json", "--outputFile.json="+ReportFile)
	default:
		return nil, "package.json names no jest or vitest, whose report says what a test did", nil
	}
	m := &module{checks: p.checks, env: nodeEnvironment}
	return p.witnessWay(test, runner, m, args, nil, func(done Done, root string) (tested, bool) { return readJest(done.Report, root, test) }), "", nil
}

// readJest takes what the report says of the one file.
func readJest(report []byte, root, test string) (found tested, readable bool) {
	var read struct {
		Success     bool `json:"success"`
		TestResults []struct {
			Name             string `json:"name"`
			Status           string `json:"status"`
			Message          string `json:"message"`
			AssertionResults []struct {
				Status          string   `json:"status"`
				FullName        string   `json:"fullName"`
				FailureMessages []string `json:"failureMessages"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if json.Unmarshal(report, &read) != nil {
		return found, false
	}
	found.success = read.Success
	// known says that a status is one of the two runners'.
	known := func(status string) bool {
		ok := slices.Contains([]string{"passed", "failed", "skipped", "pending", "todo", "disabled", "focused"}, status)
		if !ok {
			found.strange = "the status " + quoted(status)
		}
		return ok
	}
	for _, file := range read.TestResults {
		if !isFile(file.Name, root, test) || !known(file.Status) {
			continue
		}
		failed := false
		for _, a := range file.AssertionResults {
			switch {
			case !known(a.Status):
			case a.Status == "passed":
				found.passed++
			case a.Status == "failed":
				failed = true
				// Each of its messages has to be an assertion: one may be of a hook that broke.
				asserted := len(a.FailureMessages) > 0
				for _, message := range a.FailureMessages {
					asserted = asserted && assertion.MatchString(strings.TrimSpace(plain(message)))
				}
				found.failures = append(found.failures, failure{name: a.FullName, text: strings.Join(a.FailureMessages, "\n"), messages: a.FailureMessages, asserted: asserted})
			default:
				found.skipped++
			}
		}
		if file.Status == "failed" && !failed {
			found.loadError = file.Message
		}
	}
	return found, true
}
