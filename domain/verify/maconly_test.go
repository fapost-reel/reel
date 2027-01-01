package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

const macPrefix = "Built for macOS only, not run here: "

// refusedTests runs the checks of a go project whose named packages the sandbox refuses, and gives the
// lines that name tests of macOS alone.
func refusedTests(t *testing.T, files map[string]string, access string, refused ...string) (verify.Report, []string) {
	t.Helper()
	kept := ""
	for _, name := range refused {
		kept += failedIn(name, refusedBind)
	}
	kept += okIn("other") + "FAIL\n"
	p := goProject(files)
	p.answer = func(line string) verify.Done {
		switch line {
		case "go version":
			return verify.Done{Output: []byte("go version go9\n")}
		case "go test ./...":
			return verify.Done{Code: 1, Output: []byte(kept), Refused: true}
		}
		return verify.Done{}
	}
	report := p.run(t, verify.Request{Profiles: []string{"generic", "go"}, FullRun: "local", Access: access, ToCI: access != ""})
	var out []string
	for _, line := range strings.Split(report.Section(), "\n") {
		if rest, ok := strings.CutPrefix(line, macPrefix); ok {
			out = append(out, rest)
		}
	}
	return report, out
}

func testFile(head string, names ...string) string {
	out := head + "package bar\n\nimport \"testing\"\n\n"
	for _, name := range names {
		out += "func " + name + "(t *testing.T) {}\n"
	}
	return out
}

// Only what is built for darwin and not for linux is named.
func TestTestsOfMacOSAloneAreNamed(t *testing.T) {
	t.Parallel()
	_, got := refusedTests(t, map[string]string{
		"cmd/bar/a_darwin_test.go":        testFile("", "TestName", "TestMain", "Testlower") + "func (s suite) TestMethod() {}\n",
		"cmd/bar/b_darwin_arm64_test.go":  testFile("", "TestNameAndArch"),
		"cmd/bar/c_test.go":               testFile("//go:build darwin\n\n", "TestTagged"),
		"cmd/bar/d_test.go":               testFile("//go:build !linux\n\n", "TestNotLinux"),
		"cmd/bar/e_test.go":               testFile("//go:build darwin && cgo\n\n", "TestWithCgo"),
		"cmd/bar/f_test.go":               testFile("//go:build darwin || linux\n\n", "TestBoth"),
		"cmd/bar/g_test.go":               testFile("//go:build unix\n\n", "TestUnix"),
		"cmd/bar/h_test.go":               testFile("", "TestEverywhere"),
		"cmd/bar/darwin_test.go":          testFile("", "TestNamedDarwinAlone"),
		"cmd/bar/i_linux_test.go":         testFile("", "TestLinux"),
		"cmd/bar/j_darwin_test.go":        "package bar\n\nfunc Test(",
		"cmd/bar/k_darwin.go":             "package bar\n\nfunc TestNotATestFile() {}\n",
		"cmd/bar/deeper/l_darwin_test.go": testFile("", "TestOfAnotherPackage"),
		// The longest module path holds the package.
		"tool/go.mod":                  "module example.com/x/tool\n",
		"tool/run/m_darwin_test.go":    testFile("", "TestOfTheTool"),
		"example/run/n_darwin_test.go": testFile("", "TestElsewhere"),
	}, "closed", "cmd/bar", "tool/run")
	want := []string{
		"example.com/x/cmd/bar: TestName, TestNameAndArch, TestNotLinux, TestTagged, TestWithCgo",
		"example.com/x/tool/run: TestOfTheTool",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("named %q, want %q", got, want)
	}
}

// Every refused package is named, not only those the line of the refusal has room for, and the names
// change nothing of what the report says of the checks.
func TestEveryRefusedPackageHasItsMacTestsNamed(t *testing.T) {
	t.Parallel()
	files, refused := map[string]string{}, []string{}
	for i := range 32 {
		name := fmt.Sprintf("p%02d", i)
		files[name+"/p.go"] = "package " + name + "\n"
		files[name+"/x_darwin_test.go"] = testFile("", "TestIn")
		refused = append(refused, name)
	}
	report, got := refusedTests(t, files, "closed", refused...)
	if len(got) != 32 || got[31] != "example.com/x/p31: TestIn" {
		t.Errorf("%d named: %q", len(got), got)
	}
	doc := []byte("## Checks run by Reel\n\n" + report.Section())
	if ran, _ := artifacts.RanHere(doc); !ran || report.Verdict != verify.Passed || len(artifacts.LeftToCI(doc)) != 1 {
		t.Errorf("%s, ran %v, left %q", report.Verdict, ran, artifacts.LeftToCI(doc))
	}
}

// Where nothing is left to CI nothing is named: a person is asked about the refusal.
func TestNoMacTestIsNamedWhereNothingIsLeftToCI(t *testing.T) {
	t.Parallel()
	_, got := refusedTests(t, map[string]string{"cmd/bar/a_darwin_test.go": testFile("", "TestName")}, "", "cmd/bar")
	if len(got) != 0 {
		t.Errorf("named %q", got)
	}
}
