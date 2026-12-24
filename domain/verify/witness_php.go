package verify

// A test file of PHPUnit or Pest, by the JUnit report that both write.

import (
	"encoding/xml"
	"slices"
	"strings"
)

// artisan is the command a layer may run the tests of php by.
const artisan = "php artisan test"

func (p *proofs) phpWay(name string, rows []row, test string) (way, string, error) {
	why, err := p.notAsked(name, rows, test)
	command := named(rows)
	switch {
	case err != nil || why != "":
		return nil, why, err
	case !strings.HasSuffix(test, ".php"):
		return nil, "it is no test file of PHP", nil
	case command != "" && command != artisan:
		return nil, "a layer names another command for the tests of " + name, nil
	case p.files["composer.json"]:
		return nil, "composer.json is a link, which is not read", nil
	}
	manifest, err := p.read("composer.json")
	if err != nil {
		return nil, "", err
	}
	// PHPUnit does not find the tests of Pest.
	program := "phpunit"
	if required(manifest, "require", "require-dev")["pestphp/pest"] {
		program = "pest"
	}
	args := []string{"vendor/bin/" + program}
	if command == artisan {
		program, args = "artisan test", strings.Fields(artisan)
	}
	args = append(args, argument(test), "--log-junit", ReportFile)
	m := &module{checks: p.checks, env: []string{"COMPOSER_DISABLE_NETWORK=1"}}
	return p.witnessWay(test, program, m, args, nil, func(done Done, root string) (tested, bool) { return readJUnit(done.Report, root, test) }), "", nil
}

type junitSuite struct {
	XMLName xml.Name
	Suites  []junitSuite `xml:"testsuite"`
	Cases   []struct {
		Name     string `xml:"name,attr"`
		File     string `xml:"file,attr"`
		Children []struct {
			XMLName xml.Name
			Text    string `xml:",chardata"`
		} `xml:",any"`
	} `xml:"testcase"`
}

// unnamed is the text of a failure of the test name without that name, whose words say nothing of what
// failed. PHPUnit writes the class and the name in a line of their own, Pest the name and then the message
// with nothing between. A text that begins otherwise is all message. quoted has the name apart.
func unnamed(name, text string) (message, quoted string) {
	text = strings.TrimSpace(text)
	if message, ok := strings.CutPrefix(text, name); ok && name != "" {
		return message, name + "\n" + message
	}
	if first, message, more := strings.Cut(text, "\n"); more && name != "" && strings.Contains(first, "::"+name) {
		return message, text
	}
	return text, text
}

// readJUnit takes the test cases of the report that are not of another file.
func readJUnit(report []byte, root, test string) (found tested, readable bool) {
	var read junitSuite
	if xml.Unmarshal(report, &read) != nil || !slices.Contains([]string{"testsuites", "testsuite"}, read.XMLName.Local) {
		return found, false
	}
	var walk func(junitSuite)
	walk = func(suite junitSuite) {
		for _, inner := range suite.Suites {
			walk(inner)
		}
		for _, c := range suite.Cases {
			// Pest names a file by its place in the project and the test, or a class.
			file, _, _ := strings.Cut(c.File, "::")
			if strings.HasSuffix(file, ".php") && file != test && !isFile(file, root, test) {
				continue
			}
			failed, skipped := false, false
			for _, child := range c.Children {
				switch kind := child.XMLName.Local; kind {
				case "failure", "error":
					failed = true
					message, text := unnamed(c.Name, child.Text)
					found.failures = append(found.failures, failure{name: c.Name, text: text, messages: []string{message}, asserted: kind == "failure"})
				case "skipped":
					skipped = true
				case "system-out", "system-err":
				default:
					found.strange = "the element " + quoted(kind)
				}
			}
			switch {
			case failed:
			case skipped:
				found.skipped++
			default:
				found.passed++
			}
		}
	}
	walk(read)
	found.success = len(found.failures) == 0
	return found, true
}
