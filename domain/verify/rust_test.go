package verify_test

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profile-rust and profile-rust-scenarios.

// rustTable is the profile.yaml of Jig's rust profile.
const rustTable = `name: rust
detect: [Cargo.toml]
scope: [changed, map, explain, environment]
checks: [style, lint, tests]
checks.style.command: cargo
checks.style.full: fmt --check
checks.style.narrowed: fmt --check {selection}
checks.lint.command: cargo
checks.lint.full: clippy --all-targets -- -D warnings
checks.lint.narrowed: clippy --all-targets {selection} -- -D warnings
checks.tests.command: cargo
checks.tests.full: test
checks.tests.narrowed: test {selection}
`

const (
	noCargo   = "blocked (cargo not found in $PATH; what is installed in the home folder the sandbox does not read)"
	noStart   = "blocked (cargo does not start here: rustup finds no toolchain; what it keeps in the home folder a check does not read)"
	noCrate   = "skip (scope: no changed file affects this check)"
	wideCrate = "full (root manifest, lockfile, toolchain pin or a file outside any crate changed)"
)

var rustAll = []string{"cargo fmt --check", "cargo clippy --all-targets -- -D warnings", "cargo test"}

// narrowedTo are the commands of the three checks for the crates.
func narrowedTo(crates ...string) []string {
	var p strings.Builder
	for _, c := range crates {
		p.WriteString(" -p " + c)
	}
	return []string{"cargo fmt --check" + p.String(), "cargo clippy --all-targets" + p.String() + " -- -D warnings", "cargo test" + p.String()}
}

// rustProject is a workspace of two crates.
func rustProject(extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/rust/profile.yaml": rustTable, "Cargo.toml": "[workspace]\nmembers = [\"crates/a\", \"crates/b\"]\n",
		"crates/a/Cargo.toml": "[package]\nname = \"crate-a\"\nversion = \"0.1.0\"\n\n[dependencies]\nname = \"no\"\n",
		"crates/a/src/lib.rs": "",
		"crates/b/Cargo.toml": "# b\n[package]\nversion = \"0.1.0\"\nname = 'crate-b' # quoted\n", "crates/b/src/lib.rs": "",
	}
	for name, text := range extra {
		files[name] = text
	}
	return &project{files: files, answer: versions(nil)}
}

func rustLines(style, lint, tests string) []string {
	return []string{"rust: style (cargo fmt): " + style, "rust: lint (cargo clippy): " + lint, "rust: tests (cargo test): " + tests}
}

func all3(state string) []string { return rustLines(state, state, state) }

// count is how many of the commands were these words.
func (p *project) count(line string) (n int) {
	for _, c := range p.got {
		if strings.Join(c.Args, " ") == line {
			n++
		}
	}
	return n
}

func TestRustRunsCargo(t *testing.T) {
	t.Parallel()
	p := rustProject(nil)
	p.answer = versions(map[string]verify.Done{"cargo fmt --version": {Output: []byte("rustfmt 1\n")},
		"cargo clippy --version": {Output: []byte("clippy 2\n")}, "cargo --version": {Output: []byte("cargo 3\n")}})
	expect(t, "full", p, p.stacked(t, "local", nil, "rust"), verify.Passed, rustLines("pass (rustfmt 1)", "pass (clippy 2)", "pass (cargo 3)"), rustAll)
	for _, c := range p.got {
		if c.Args[0] != "cargo" {
			continue
		}
		for _, v := range []string{"CARGO_NET_OFFLINE=true", "RUSTUP_AUTO_INSTALL=0"} {
			if !slices.Contains(c.Env, v) {
				t.Errorf("%q without %s: %q", c.Args, v, c.Env)
			}
		}
		// What is built lies in no tree, where an agent could have put it.
		if _, ok := c.Dirs["CARGO_TARGET_DIR"]; !ok {
			t.Errorf("%q builds in the tree", c.Args)
		}
	}

	p = rustProject(nil)
	p.answer = versions(map[string]verify.Done{rustAll[0]: {Code: 1}, rustAll[1]: {Code: 101}, rustAll[2]: {Code: 101}})
	expect(t, "fails", p, p.stacked(t, "local", nil, "rust"), verify.Failed, all3("fail (1.2.3)"), rustAll)

	for name, c := range map[string]struct {
		question string
		lines    []string
		ran      []string
	}{
		"no rustfmt": {"cargo fmt --version", rustLines("skip (rustfmt not installed)", "pass (1.2.3)", "pass (1.2.3)"), rustAll[1:]},
		"no clippy": {"cargo clippy --version", rustLines("pass (1.2.3)", "skip (clippy not installed)", "pass (1.2.3)"),
			[]string{rustAll[0], rustAll[2]}},
		"no toolchain": {"cargo --version", all3(noStart), nil},
	} {
		p = rustProject(nil)
		p.answer = versions(map[string]verify.Done{c.question: {Code: 1}})
		verdict := verify.Passed
		if c.ran == nil {
			verdict = verify.Blocked
		}
		expect(t, name, p, p.stacked(t, "local", nil, "rust"), verdict, c.lines, c.ran)
		if n := p.count(c.question); n != 1 {
			t.Errorf("%s: asked %d times", name, n)
		}
	}
}

func TestRustWithoutCargo(t *testing.T) {
	t.Parallel()
	p := rustProject(nil)
	p.missing = []string{"cargo"}
	expect(t, "missing", p, p.stacked(t, "local", nil, "rust"), verify.Blocked, all3(noCargo), nil)

	p = rustProject(map[string]string{"README.md": ""})
	p.missing = []string{"cargo"}
	expect(t, "documents", p, p.stacked(t, "ci", []string{"README.md"}, "rust"), verify.Passed, all3(noCrate), nil)
	if len(p.got) != 0 {
		t.Errorf("asked %+v", p.got)
	}

	// Another profile that passed does not stand in for this one.
	p = rustProject(map[string]string{".ai/profiles/go/profile.yaml": goTable, "go.mod": "module example.com/x\n", "a.go": "package a\n"})
	p.missing = []string{"cargo"}
	if report := p.stacked(t, "local", nil, "go", "rust"); report.Verdict != verify.Blocked {
		t.Errorf("beside go: %s %q", report.Verdict, report.Lines())
	}

	// A check that a layer dropped or another profile covers says so, and not that cargo is missing.
	p = rustProject(map[string]string{
		".ai/profiles/own/profile.yaml": "name: own\ncovers: [rust:tests]\n", ".ai/profiles/own/verify.sh": "",
		".ai/profiles/warehouse/profile.yaml": "name: warehouse\nextends: rust\nchecks.style.drop: true\nchecks.lint.drop: true\n",
	})
	p.missing = []string{"cargo"}
	report := p.covering(t, "local", nil, "own", "warehouse", "rust")
	for _, want := range rustLines("skip (scope: dropped by warehouse, rust:style)", "skip (scope: dropped by warehouse, rust:lint)",
		"skip (scope: covered by own, rust:tests)") {
		if !slices.Contains(report.Lines(), want) {
			t.Errorf("covered and dropped: %q", report.Lines())
		}
	}
	if len(p.got) != 1 {
		t.Errorf("asked %+v", p.got)
	}
}

func TestRustNarrowsToTheCrates(t *testing.T) {
	t.Parallel()
	one := func(crates string) []string { return all3("pass (1.2.3, scope: crates " + crates + ")") }
	left := func(why string) []string { return all3("skip (scope: " + why + leftToCI) }
	wide := left(wideCrate)
	solo := map[string]string{"Cargo.toml": "[package]\nname = \"solo\"\n", "src/main.rs": "", ".cargo/other.toml": ""}
	for name, c := range map[string]struct {
		changed []string
		extra   map[string]string
		lines   []string
		ran     []string
	}{
		"one crate": {changed: []string{"crates/a/src/lib.rs"}, lines: one("crate-a"), ran: narrowedTo("crate-a")},
		"two crates": {changed: []string{"crates/a/src/lib.rs", "crates/b/src/lib.rs"}, lines: one("crate-a,crate-b"),
			ran: narrowedTo("crate-a", "crate-b")},
		"a member's manifest": {changed: []string{"crates/a/Cargo.toml"}, lines: one("crate-a"), ran: narrowedTo("crate-a")},
		"the only crate":      {changed: []string{"Cargo.toml"}, extra: solo, lines: one("solo"), ran: narrowedTo("solo")},
		"a deleted file":      {changed: []string{"crates/a/src/gone.rs"}, lines: one("crate-a"), ran: narrowedTo("crate-a")},
		"the lock":            {changed: []string{"Cargo.lock"}, lines: wide},
		"cargo's settings":    {changed: []string{".cargo/config.toml"}, lines: wide},
		"deleted settings":    {changed: []string{".cargo/config.toml"}, extra: solo, lines: wide},
		"the toolchain":       {changed: []string{"rust-toolchain.toml"}, lines: wide},
		"the root manifest":   {changed: []string{"Cargo.toml"}, lines: wide},
		"outside any crate":   {changed: []string{"notes.txt"}, lines: wide},
		"a vendored crate": {changed: []string{"vendor/x/src/lib.rs"}, extra: map[string]string{"vendor/x/Cargo.toml": "[package]\nname = \"x\"\n"},
			lines: wide},
		"vendored in a crate": {changed: []string{"crates/a/vendor/x/src/lib.rs"}, lines: wide},
		"documents":           {changed: []string{"README.md", "crates/a/docs.md"}, lines: all3(noCrate)},
		"a map that leaves it out": {changed: []string{"crates/a/src/lib.rs"},
			extra: map[string]string{".ai/verify/rust.map": "crates/a/src/lib.rs -\n"}, lines: all3(noCrate)},
		"a map to another crate": {changed: []string{"crates/a/src/lib.rs"},
			extra: map[string]string{".ai/verify/rust.map": "crates/a/src/lib.rs crate-b\n"}, lines: one("crate-b"), ran: narrowedTo("crate-b")},
		"an unknown crate": {changed: []string{"crates/a/src/lib.rs"},
			extra: map[string]string{".ai/verify/rust.map": "crates/a/src/lib.rs no-such-crate\n"}, lines: left("crate 'no-such-crate' not declared")},
		"a crate beside the lock": {changed: []string{"crates/a/src/lib.rs", "Cargo.lock"},
			lines: all3("pass (1.2.3, scope: crates crate-a, full set left to CI)"), ran: narrowedTo("crate-a")},
	} {
		p := rustProject(c.extra)
		expect(t, name, p, p.stacked(t, "ci", c.changed, "rust"), verify.Passed, c.lines, c.ran)
	}
}

// strict is a snapshot: it has the text of no link and of nothing the runtime was not told to load.
type strict struct{ *project }

func (s strict) Read(name string) ([]byte, error) {
	if slices.Contains(s.links, name) || !verify.Reads(name) && !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".map") {
		return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}
	return s.project.Read(name)
}

func TestRustReadsOnlyWhatASnapshotHolds(t *testing.T) {
	t.Parallel()
	p := rustProject(map[string]string{"vendor/x/Cargo.toml": "[package]\nname = \"x\"\n", "linked/Cargo.toml": "", "linked/src/lib.rs": ""})
	p.links = []string{"linked/Cargo.toml"}
	req := verify.Request{Profiles: []string{"generic", "rust"}, Root: root, FullRun: "ci", Stacks: true,
		Changed: []string{"crates/a/src/lib.rs", "vendor/x/src/lib.rs", "linked/src/lib.rs"}}
	report, err := verify.Run(context.Background(), req, strict{p}, p)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, "snapshot", p, report, verify.Passed, all3("pass (1.2.3, scope: crates crate-a, full set left to CI)"), narrowedTo("crate-a"))
	for name, want := range map[string]bool{"Cargo.toml": true, "crates/a/Cargo.toml": true, "Gemfile.lock": true, "pyproject.toml": true,
		"vendor/x/Cargo.toml": false, "a/vendor/x/Cargo.toml": false, "Cargo.lock": false, "Gemfile": false} {
		if verify.Reads(name) != want {
			t.Errorf("Reads(%q) = %v", name, !want)
		}
	}
}

func TestRustWhatTheSetUpLacks(t *testing.T) {
	t.Parallel()
	const (
		failed = "fail (1.2.3)"
		crates = "blocked (a crate the project asks for is not in the tree; a check installs nothing, and what cargo keeps in the " +
			"home folder it does not read: cargo vendor puts the crates into the project, and a folder git does not keep comes into a " +
			"run's tree only by worktree.carry)"
		machine = "blocked (the build misses a library or a tool of this Mac)"
		version = "blocked (the project asks for another version of Rust than the one installed)"
		offline = "\nAs a reminder, you're using offline mode (--offline) which can sometimes cause surprising resolution failures"
	)
	for name, c := range map[string]struct{ output, want string }{
		"a download": {"  attempting to make an HTTP request, but --offline was specified", crates},
		"offline":    {"error: you are in the offline mode", crates},
		"no index":   {"error: can't check for updates in offline mode", crates},
		"no crate":   {"error: no matching package named `serde` found\nlocation searched: crates.io index" + offline, crates},
		"a note":     {"note: offline mode (via `--offline`) can sometimes cause surprising resolution failures", crates},
		"vendored": {"error: no matching package named `serde` found\nlocation searched: directory source `<tree>/vendor` " +
			"(which is replacing registry `crates-io`)" + offline, crates},
		// A path the change wrote is the change's to mend.
		"a path of the tree": {"error: no matching package named `x` found\nlocation searched: <tree>/x" + offline, failed},
		"a path elsewhere":   {"error: no matching package named `x` found\nlocation searched: /opt/x" + offline, failed},
		"a package beside it": {"error: no matching package named `x` found\nlocation searched: file:///w/x\nhelp: package `y` exists at `<tree>/x`\n" +
			"note: offline mode (via `--offline`) can sometimes cause surprising resolution failures", failed},
		"a system library":   {"The system library `openssl` required by crate `openssl-sys` was not found.", machine},
		"no linker":          {"error: linker `cc` not found", machine},
		"no library":         {"  = note: ld: library 'ssl' not found", machine},
		"no library, older":  {"  = note: ld: library not found for -lssl", machine},
		"no developer tools": {"xcrun: error: invalid active developer path (/Library/Developer/CommandLineTools)", machine},
		"rustc too old":      {"rustc 1.80 is not supported by the following package:", version},
		"required":           {"error: package `x v1` cannot be built because it requires rustc 1.80 or newer", version},
		"cargo too old":      {"this version of Cargo is older than the `2024` edition", version},
		"not stabilized":     {"feature `edition2024` is not stabilized in this version of Cargo", version},
		"a new lock": {"error: lock file version `4` was found, but this version of Cargo does not understand this lock file, " +
			"perhaps Cargo needs to be updated?", version},
		"a newer lock":  {"lock file version 4 requires `-Znext-lockfile-bump`", version},
		"a failed test": {"test tests::a ... FAILED", failed},
		"an error":      {"error[E0308]: mismatched types", failed},
		"a permission":  {`Os { code: 1, kind: PermissionDenied, message: "Operation not permitted" }`, "blocked (the sandbox or the closed network refused it)"},
	} {
		p := rustProject(nil)
		done := verify.Done{Code: 101, Output: []byte(c.output + "\n")}
		for line := range strings.Lines(c.output + "\n") {
			done.Refused = done.Refused || verify.Refusal([]byte(line))
		}
		p.answer = versions(map[string]verify.Done{"cargo test": done})
		report := p.stacked(t, "local", nil, "rust")
		if got := report.Lines(); len(got) != 3 || got[2] != "rust: tests (cargo test): "+c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A crate outside the root workspace is told by cargo, asked before and not read from what failed.
func TestRustACrateOfAnotherWorkspace(t *testing.T) {
	t.Parallel()
	const metadata = "cargo metadata --no-deps --format-version 1"
	outside := func(crate string) string {
		return "crate '" + crate + "' is not of the root workspace, full set left to CI)"
	}
	members := verify.Done{Output: []byte(`{"packages": [{"name": "crate-a", "dependencies": [{"name": "crate-b"}]}]}`)}
	for name, c := range map[string]struct {
		said    verify.Done
		changed []string
		lines   []string
		ran     []string
	}{
		"beside a member": {members, []string{"crates/a/src/lib.rs", "crates/b/Cargo.toml"}, all3("pass (1.2.3, scope: crates crate-a, " + outside("crate-b")),
			narrowedTo("crate-a")},
		"alone": {members, []string{"crates/b/Cargo.toml"}, all3("skip (scope: " + outside("crate-b")), nil},
		"cargo cannot tell": {verify.Done{Code: 101}, []string{"crates/b/src/lib.rs"}, all3("pass (1.2.3, scope: crates crate-b)"),
			narrowedTo("crate-b")},
		"killed": {verify.Done{Code: 137}, []string{"crates/b/src/lib.rs"}, all3("incomplete (the question which crates the workspace has was killed)"), nil},
	} {
		p := rustProject(nil)
		p.answer = versions(map[string]verify.Done{metadata: c.said})
		verdict := verify.Passed
		if name == "killed" {
			verdict = verify.Unfinished
		}
		expect(t, name, p, p.stacked(t, "ci", c.changed, "rust"), verdict, c.lines, c.ran)
		if n := p.count(metadata); n != 1 && name != "killed" {
			t.Errorf("%s: asked %d times", name, n)
		}
	}

	// A test that prints cargo's words is a red one all the same.
	p := rustProject(nil)
	p.answer = versions(map[string]verify.Done{metadata: members, "cargo test -p crate-a": {Code: 101,
		Output: []byte("running 1 test\nerror: package `crate-a` is not a member of the workspace\ntest a ... FAILED\n")}})
	if report := p.stacked(t, "ci", []string{"crates/a/src/lib.rs"}, "rust"); report.Verdict != verify.Failed {
		t.Errorf("a test that prints it: %s %q", report.Verdict, report.Lines())
	}
}

// A component that the project sets up is no skip: the check would have run.
func TestRustAComponentTheProjectNames(t *testing.T) {
	t.Parallel()
	p := rustProject(map[string]string{"rustfmt.toml": "", "crates/a/.clippy.toml": "", "a/vendor/x/clippy.toml": ""})
	p.answer = versions(map[string]verify.Done{"cargo fmt --version": {Code: 1}, "cargo clippy --version": {Code: 1}})
	expect(t, "named", p, p.stacked(t, "local", nil, "rust"), verify.Blocked, rustLines(
		"blocked (the project has rustfmt.toml, but rustfmt is not installed and a check installs nothing)",
		"blocked (the project has crates/a/.clippy.toml, but clippy is not installed and a check installs nothing)", "pass (1.2.3)"), rustAll[2:])
}

func TestRustTheTableAndAPlan(t *testing.T) {
	t.Parallel()
	p := rustProject(map[string]string{".ai/profiles/rust/profile.yaml": strings.Replace(rustTable, "-- -D warnings\nchecks.tests", "-- -W x\nchecks.tests", 1)})
	p.stacked(t, "ci", []string{"crates/a/src/lib.rs"}, "rust")
	if !slices.Contains(p.ran, "cargo clippy --all-targets -p crate-a -- -W x") {
		t.Errorf("a changed row: %q", p.ran)
	}

	p = rustProject(map[string]string{".ai/profiles/rust/profile.yaml": "name: rust\n"})
	report := p.stacked(t, "local", nil, "rust")
	lines := report.Lines()
	if report.Verdict != verify.Failed || len(lines) != 3 || !strings.Contains(lines[0], "fail (profile.yaml names no check 'style'") || len(p.ran) != 0 {
		t.Errorf("no table: %s %q", report.Verdict, lines)
	}

	p = rustProject(nil)
	var told []string
	p.run(t, verify.Request{Profiles: []string{"generic", "rust"}, FullRun: "ci", Changed: []string{"crates/a/src/lib.rs"}, Stacks: true,
		Search: nobody, Tell: func(line string) { told = append(told, line) }})
	want := []string{"plan: rust: style (cargo fmt): conditional (needs the question whether rustfmt is installed)",
		"plan: rust: lint (cargo clippy): conditional (needs the question whether clippy is installed)",
		"plan: rust: tests (cargo test): filtered (-p crate-a)"}
	if !slices.Equal(told, want) || len(p.ran) != 3 || p.count("cargo --version") != 1 || p.count("cargo fmt --version") != 1 {
		t.Errorf("%q ran %q", told, p.ran)
	}
}

func TestRustItsLockAndWhatDecidesItsChecks(t *testing.T) {
	t.Parallel()
	p := rustProject(map[string]string{"README.md": "", "Cargo.lock": ""})
	report := p.run(t, verify.Request{Profiles: []string{"generic", "rust"}, FullRun: "local", Changed: []string{"README.md"}, Stacks: true,
		Search: func(_ context.Context, pattern string) ([]string, error) {
			if strings.Contains(pattern, "README") {
				return []string{"Cargo.lock"}, nil
			}
			return nil, nil
		}})
	if !strings.Contains(strings.Join(report.Lines(), "\n"), "no check reads what changed") {
		t.Errorf("%q", report.Lines())
	}

	p = rustProject(nil)
	const decides = "Cargo.toml, crates/a/Cargo.toml, .cargo/config.toml, rust-toolchain, rustfmt.toml, .rustfmt.toml, clippy.toml, .clippy.toml, crates/a/rustfmt.toml, crates/a/clippy.toml"
	report = p.stacked(t, "local", append(strings.Split(decides, ", "), "crates/a/src/lib.rs"), "rust")
	if want := "The change touches what decides the checks: " + decides; !strings.Contains(report.Section(), want) {
		t.Errorf("%s", report.Section())
	}
}
