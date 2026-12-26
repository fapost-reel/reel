package verify_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-swift and profile-swift-scenarios. That `jig init` detects the profile is none of
// Reel's: it detects no profile. What the script of a command does is tried in the real sandbox.

// swiftTable is the profile.yaml of Jig's swift profile.
const swiftTable = `name: swift
detect: [Package.swift]
scope: [changed, map, explain, environment]
checks: [build, tests]
checks.build.command: swift
checks.build.full: build
checks.tests.command: swift
checks.tests.full: test
`

const (
	noSwift      = "blocked (swift not found in $PATH; what is installed in the home folder the sandbox does not read)"
	noSwiftStart = "blocked (swift does not start here: Xcode or its Command Line Tools are missing or not set up)"
	swiftDocs    = "skip (scope: only documentation changed)"
	swiftWide    = "skip (scope: not narrowable" + leftToCI
)

var swiftBoth = []string{"swift build", "swift test"}

// swiftVersion is the line of the question which swift this is, which finds the answers of xcrun.
const swiftVersion = `/bin/sh -c export xcrun_db="$REEL_SWIFT/xcrun_db"; exec "$@" sh swift --version`

// swiftAsksXcrun says whether a command is the question where the tools and the SDKs are.
func swiftAsksXcrun(c verify.Command) bool {
	return c.Question && strings.Contains(strings.Join(c.Args, " "), "--show-sdk-platform-path")
}

func swiftProject(extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/swift/profile.yaml": swiftTable, "Package.swift": "// swift-tools-version:5.9\n",
		"Sources/App/main.swift": "", "README.md": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	return &project{files: files, answer: versions(nil)}
}

func swiftLines(build, tests string) []string {
	return []string{"swift: build (swift build): " + build, "swift: tests (swift test): " + tests}
}

func both(state string) []string { return swiftLines(state, state) }

// words are the words of the table that each command of a check was given to run.
func (p *project) words() (out []string) {
	for _, c := range p.got {
		switch {
		case c.Question:
		case len(c.Args) > 4 && c.Args[0] == "/bin/sh" && c.Args[1] == "-c":
			out = append(out, strings.Join(c.Args[4:], " "))
		default:
			out = append(out, "unwrapped: "+strings.Join(c.Args, " "))
		}
	}
	return out
}

// swiftRan is expect for a profile whose commands go through its script.
func swiftRan(t *testing.T, name string, p *project, report verify.Report, verdict verify.Verdict, lines, ran []string) {
	t.Helper()
	p.ran = p.words()
	expect(t, name, p, report, verdict, lines, ran)
}

// swiftEnds makes the commands whose words end so end that way.
func swiftEnds(done map[string]verify.Done) func(string) verify.Done {
	return func(line string) verify.Done {
		for words, d := range done {
			if strings.HasSuffix(line, words) {
				return d
			}
		}
		return versions(nil)(line)
	}
}

func TestSwiftRunsSwift(t *testing.T) {
	t.Parallel()
	p := swiftProject(nil)
	swiftRan(t, "full", p, p.stacked(t, "local", nil, "swift"), verify.Passed, both("pass (1.2.3)"), swiftBoth)
	for _, c := range p.got {
		if c.Question {
			continue
		}
		// What is built and cached lies in no tree, where an agent could have put it. The fake answers
		// the question of xcrun with nothing, so nothing is given.
		if files, ok := c.Dirs["REEL_SWIFT"]; !ok || len(files) != 0 {
			t.Errorf("%q: the folder of its own %v", c.Args[4:], c.Dirs)
		}
		if home, ok := c.Dirs["HOME"]; !ok || len(home) != 0 {
			t.Errorf("%q: the home folder %v", c.Args[4:], c.Dirs)
		}
	}
	if n := p.count(swiftVersion); n != 1 {
		t.Errorf("asked %d times", n)
	}

	for name, c := range map[string]struct {
		done  map[string]verify.Done
		lines []string
	}{
		"both fail":   {map[string]verify.Done{" swift build": {Code: 1}, " swift test": {Code: 1}}, both("fail (1.2.3)")},
		"a red build": {map[string]verify.Done{" swift build": {Code: 1}}, swiftLines("fail (1.2.3)", "pass (1.2.3)")},
	} {
		p = swiftProject(nil)
		p.answer = swiftEnds(c.done)
		swiftRan(t, name, p, p.stacked(t, "local", nil, "swift"), verify.Failed, c.lines, swiftBoth)
	}

	p = swiftProject(nil)
	p.answer = versions(map[string]verify.Done{swiftVersion: {Code: 72}})
	swiftRan(t, "it does not start", p, p.stacked(t, "local", nil, "swift"), verify.Blocked, both(noSwiftStart), nil)
	if n := p.count(swiftVersion); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// A command finds in its folder what xcrun answered Reel before any of the project's ran, and nothing else.
func TestSwiftGivesEachCommandTheAnswersOfXcrun(t *testing.T) {
	t.Parallel()
	const answers = "XR1L\x00metal|/usr/bin/metal\x00"
	p := swiftProject(nil)
	p.answer = func(line string) verify.Done {
		last := p.got[len(p.got)-1]
		if swiftAsksXcrun(last) {
			return verify.Done{Output: []byte(answers)}
		}
		done := versions(nil)(line)
		if !last.Question {
			// A check that writes into what it was given.
			if given := last.Dirs["REEL_SWIFT"]; len(given["xcrun_db"]) > 0 {
				if string(given["xcrun_db"]) != answers || len(given) != 1 || len(last.Dirs["HOME"]) != 0 {
					t.Errorf("%q was given %q, home %q", line, given, last.Dirs["HOME"])
				}
				given["xcrun_db"][0], given["planted"] = 'Y', nil
			} else {
				t.Errorf("%q was given no answers: %q", line, given)
			}
		}
		return done
	}
	swiftRan(t, "full", p, p.stacked(t, "local", nil, "swift"), verify.Passed, both("pass (1.2.3)"), swiftBoth)
	asked, checked := 0, false
	for _, c := range p.got {
		checked = checked || !c.Question
		if swiftAsksXcrun(c) {
			asked++
			if checked {
				t.Error("asked after a command of the project ran")
			}
		}
		if strings.Join(c.Args, " ") == swiftVersion && string(c.Dirs["REEL_SWIFT"]["xcrun_db"]) != answers {
			t.Errorf("the version was asked with %q", c.Dirs["REEL_SWIFT"])
		}
	}
	if asked != 1 || p.count(swiftVersion) != 1 {
		t.Errorf("asked xcrun %d times, the version %d", asked, p.count(swiftVersion))
	}

	// Without an answer the checks go on in an empty folder, as slow as without the question.
	for name, answer := range map[string]verify.Done{"nothing": {}, "a failed question": {Code: 1, Output: []byte(answers)},
		"a killed one": {Code: -1, Output: []byte(answers)}} {
		p = swiftProject(nil)
		p.answer = func(line string) verify.Done {
			if swiftAsksXcrun(p.got[len(p.got)-1]) {
				return answer
			}
			return versions(nil)(line)
		}
		swiftRan(t, name, p, p.stacked(t, "local", nil, "swift"), verify.Passed, both("pass (1.2.3)"), swiftBoth)
		for _, c := range p.got {
			if files := c.Dirs["REEL_SWIFT"]; len(files) != 0 {
				t.Errorf("%s: %q was given %q", name, c.Args, files)
			}
		}
	}
}

func TestSwiftWithoutSwift(t *testing.T) {
	t.Parallel()
	p := swiftProject(nil)
	p.missing = []string{"swift"}
	swiftRan(t, "missing", p, p.stacked(t, "local", nil, "swift"), verify.Blocked, both(noSwift), nil)
	if n := p.count(swiftVersion); n != 0 {
		t.Errorf("asked %d times", n)
	}

	// Another profile that passed does not stand in for this one.
	p = swiftProject(map[string]string{".ai/profiles/go/profile.yaml": goTable, "go.mod": "module example.com/x\n", "a.go": "package a\n"})
	p.missing = []string{"swift"}
	if report := p.stacked(t, "local", nil, "go", "swift"); report.Verdict != verify.Blocked {
		t.Errorf("beside go: %s %q", report.Verdict, report.Lines())
	}
}

func TestSwiftNeverNarrows(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		changed []string
		extra   map[string]string
		lines   []string
	}{
		"code":                {changed: []string{"Sources/App/main.swift"}, lines: both(swiftWide)},
		"the manifest":        {changed: []string{"Package.swift"}, lines: both(swiftWide)},
		"documents and code":  {changed: []string{"README.md", "Sources/App/main.swift"}, lines: both(swiftWide)},
		"documents alone":     {changed: []string{"README.md", "docs/guide.txt"}, lines: both(swiftDocs)},
		"a text of no folder": {changed: []string{"notes.txt"}, lines: both(swiftWide)},
		"a map's -": {changed: []string{"Sources/App/main.swift"},
			extra: map[string]string{".ai/verify/swift.map": "Sources/App/main.swift -\n"}, lines: both(swiftDocs)},
		"a map's ALL": {changed: []string{"README.md"},
			extra: map[string]string{".ai/verify/swift.map": "README.md ALL\n"}, lines: both(swiftWide)},
	} {
		p := swiftProject(c.extra)
		swiftRan(t, name, p, p.stacked(t, "ci", c.changed, "swift"), verify.Passed, c.lines, nil)
		if len(p.got) != 0 {
			t.Errorf("%s: asked %+v", name, p.got)
		}
	}
}

func TestSwiftTheTable(t *testing.T) {
	t.Parallel()
	p := swiftProject(map[string]string{".ai/profiles/swift/profile.yaml": strings.Replace(swiftTable, "full: test", "full: test --parallel", 1)})
	p.stacked(t, "local", nil, "swift")
	if want := []string{"swift build", "swift test --parallel"}; !slices.Equal(p.words(), want) {
		t.Errorf("a changed row: %q", p.words())
	}

	p = swiftProject(map[string]string{".ai/profiles/swift/profile.yaml": "name: swift\n"})
	report := p.stacked(t, "local", nil, "swift")
	lines := report.Lines()
	if report.Verdict != verify.Failed || len(lines) != 2 || !strings.Contains(lines[0], "fail (profile.yaml names no check 'build'") ||
		!strings.Contains(lines[1], "fail (profile.yaml names no check 'tests'") || len(p.words()) != 0 {
		t.Errorf("no table: %s %q", report.Verdict, lines)
	}
}

func TestSwiftACheckAnotherTookOver(t *testing.T) {
	t.Parallel()
	covered := map[string]string{
		".ai/profiles/own/profile.yaml": "name: own\ncovers: [swift:build, swift:tests]\n", ".ai/profiles/own/verify.sh": "",
	}
	p := swiftProject(covered)
	p.missing = []string{"swift"}
	report := p.covering(t, "local", nil, "own", "swift")
	for _, want := range swiftLines("skip (scope: covered by own, swift:build)", "skip (scope: covered by own, swift:tests)") {
		if !slices.Contains(report.Lines(), want) {
			t.Errorf("covered: %q", report.Lines())
		}
	}
	if len(p.got) != 1 {
		t.Errorf("asked %+v", p.got)
	}

	p = swiftProject(map[string]string{".ai/profiles/own/profile.yaml": "name: own\nextends: swift\nchecks.build.drop: true\n"})
	swiftRan(t, "dropped", p, p.stacked(t, "local", nil, "own", "swift"), verify.Passed,
		swiftLines("skip (scope: dropped by own, swift:build)", "pass (1.2.3)"), swiftBoth[1:])
}

func TestSwiftAPlanAndWhatDecidesItsChecks(t *testing.T) {
	t.Parallel()
	p := swiftProject(nil)
	var told []string
	p.run(t, verify.Request{Profiles: []string{"generic", "swift"}, FullRun: "ci", Changed: []string{"README.md", "Sources/App/main.swift"},
		Stacks: true, Search: nobody, Tell: func(line string) { told = append(told, line) }})
	want := []string{"plan: swift: build (swift build): " + swiftWide, "plan: swift: tests (swift test): " + swiftWide}
	if !slices.Equal(told, want) || len(p.got) != 0 {
		t.Errorf("%q ran %+v", told, p.got)
	}

	// A change of a document that nothing reads runs none, as the plan of swift allows.
	p = swiftProject(nil)
	report := p.run(t, verify.Request{Profiles: []string{"generic", "swift"}, FullRun: "local", Changed: []string{"README.md"}, Stacks: true,
		Search: nobody})
	if !strings.Contains(strings.Join(report.Lines(), "\n"), "no check reads what changed") || len(p.words()) != 0 {
		t.Errorf("%q ran %q", report.Lines(), p.words())
	}

	p = swiftProject(nil)
	const decides = "Package.swift, Package@swift-5.9.swift, Package.resolved, .swift-version, .swiftpm/configuration/mirrors.json, Local/Package.swift"
	report = p.stacked(t, "local", append(strings.Split(decides, ", "), "Sources/App/main.swift"), "swift")
	if want := "The change touches what decides the checks: " + decides; !strings.Contains(report.Section(), want) {
		t.Errorf("%s", report.Section())
	}
}

// A plan says of each check what the run would do, and starts no swift for it.
func TestSwiftAPlanOfATakenOverCheckAndAnEmptyTable(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		extra    map[string]string
		profiles []string
		want     []string
	}{
		"covered": {map[string]string{".ai/profiles/own/profile.yaml": "name: own\ncovers: [swift:build, swift:tests]\n",
			".ai/profiles/own/verify.sh": ""}, []string{"own", "swift"},
			swiftLines("skip (scope: covered by own, swift:build)", "skip (scope: covered by own, swift:tests)")},
		"no table": {map[string]string{".ai/profiles/swift/profile.yaml": "name: swift\n"}, []string{"swift"},
			swiftLines("fail (profile.yaml names no check 'build'", "fail (profile.yaml names no check 'tests'")},
	} {
		p := swiftProject(c.extra)
		var told []string
		p.run(t, verify.Request{Profiles: append([]string{"generic"}, c.profiles...), FullRun: "local",
			Changed: []string{"Sources/App/main.swift"}, Stacks: true, Search: nobody, Main: p,
			Tell: func(line string) { told = append(told, line) }})
		for _, want := range c.want {
			if !slices.ContainsFunc(told, func(line string) bool { return strings.HasPrefix(line, "plan: "+want) }) {
				t.Errorf("%s: no %q in %q", name, want, told)
			}
		}
		if n := p.count(swiftVersion); name == "covered" && n != 0 {
			t.Errorf("%s: asked %d times", name, n)
		}
	}
}

// The words are what swift printed here, or what its sources print; the paths are shortened.
func TestSwiftWhatTheSetUpLacks(t *testing.T) {
	t.Parallel()
	const (
		failed   = "fail (1.2.3)"
		refused  = "blocked (the sandbox or the closed network refused it)"
		packages = "blocked (the packages the project asks for are not in the tree; a check installs nothing and goes to no network: " +
			"swift package resolve in the project's folder puts them into .build, which comes into a run's tree only by worktree.carry)"
		version  = "blocked (the project asks for another version of Swift than the one installed)"
		noTests  = "blocked (the tests need Xcode, which this Mac's tools are not)"
		noSystem = "blocked (the build system of the installed tools does not start)"
		noTools  = "blocked (Xcode or its Command Line Tools are not set up)"
		setUp    = "blocked (swift is not set up: a link)"
	)
	for name, c := range map[string]struct{ output, want string }{
		"a clone": {"Fetching https://dep.invalid/dep.git\nerror: Failed to clone repository https://dep.invalid/dep.git:", packages},
		// What git says of the closed network wins: it is a refusal before it is a missing package.
		"a clone with git's words": {"error: Failed to clone repository https://dep.invalid/dep.git:\n    fatal: unable to access " +
			"'https://dep.invalid/dep.git/': Could not resolve host: dep.invalid", refused},
		"a mirror gone": {"error: Git command 'git -C <state>/checks/HOME/Library/Caches/org.swift.swiftpm/repositories/dep-b159a02d config " +
			"--get remote.origin.url' failed: fatal: cannot change to '<state>/x': No such file or directory", packages},
		"a fetch":            {"error: 'tree': failed to fetch updates from remote repositories", packages},
		"a binary":           {"error: failed downloading 'https://dep.invalid/b.zip' which is required by binary target 'B': badResponseStatusCode(404)", packages},
		"a registry":         {"error: failed fetching mona.dep releases list from https://reg.invalid: A server with the specified hostname could not be found.", packages},
		"a registry version": {"error: failed downloading mona.dep version 1.0.0 source archive from https://reg.invalid: badResponseStatusCode(404)", packages},
		"a tool":             {"error: Operation not permitted\nerror: GenerateDSYMFile x.dSYM failed with a nonzero exit code.", refused},
		"a version":          {"error: 'tree': package 'tree' is using Swift tools version 9.0.0 but the installed version is 6.4.4", version},
		"no XCTest":          {"<tree>/Tests/TinyTests/T.swift:1:8: error: no such module 'XCTest'", noTests},
		"no Testing":         {"<tree>/Tests/TinyTests/T.swift:1:8: \x1b[1;31merror: \x1b[1;39mno such module 'Testing'\x1b[0;0m", noTests},
		"no system":          {"error: Could not initialize build system", noSystem},
		"a license":          {"You have not agreed to the Xcode license agreements.", noTools},
		"a path":             {"xcrun: error: invalid active developer path (/Library/Developer/CommandLineTools)", noTools},
		"a utility":          {"xcrun: error: unable to find utility \"xctest\", not a developer tool or in PATH", noTools},
		"the set-up":         {"ln: <state>/checks/REEL_SWIFT/usr/bin/x: File exists\nreel: swift is not set up: a link", setUp},
		"denied":             {"[64 / 124]\nerror: permissionDenied\nerror: Build failed\nerror: fatalError", refused},
		"foundation": {"error: unexpected service error: build aborted due to an internal error: unable to write manifest to " +
			`'/private/tmp/x/manifest.json': Error Domain=NSCocoaErrorDomain Code=513 "no" UserInfo={NSUnderlyingError=0x1 ` +
			`{Error Domain=NSPOSIXErrorDomain Code=1 "Operation not permitted"}}`, refused},
		"a failed test":              {"T.swift:4: error: -[TinyTests.T testTwo] : XCTAssertEqual failed: (\"2\") is not equal to (\"3\")", failed},
		"a red one of Swift Testing": {"✘ Test twoIsTwo() recorded an issue at T.swift:5:25: Expectation failed: two() == 3", failed},
		"an error":                   {"Tiny.swift:1:28: error: cannot convert return expression of type 'String' to return type 'Int'", failed},
		"another module":             {"T.swift:1:8: error: no such module 'Dep'", failed},
		"words of the set-up":        {"XCTAssertEqual failed: (\"reel: swift is not set up: a link\")", failed},
	} {
		done := verify.Done{Code: 1, Output: []byte(c.output + "\n")}
		for line := range strings.Lines(c.output + "\n") {
			done.Refused = done.Refused || verify.Refusal([]byte(line))
		}
		p := swiftProject(nil)
		p.answer = swiftEnds(map[string]verify.Done{" swift test": done})
		report := p.stacked(t, "local", nil, "swift")
		if got := report.Lines(); len(got) != 2 || got[1] != "swift: tests (swift test): "+c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		// The line that tells it is one the runtime keeps of a long output.
		if strings.HasPrefix(c.want, "blocked (") && c.want != refused {
			i := slices.IndexFunc(p.got, func(x verify.Command) bool { return !x.Question })
			kept := i >= 0 && slices.ContainsFunc(strings.Split(c.output, "\n"), func(line string) bool { return p.got[i].Keep.MatchString(line) })
			if !kept {
				t.Errorf("%s: no line is kept", name)
			}
		}
	}
}
