package release

import (
	"slices"
	"testing"
)

func TestReadsEachKindOfVersionFile(t *testing.T) {
	for _, c := range []struct {
		name, file, content string
		want                []string
	}{
		// The cases of Jig's versionIn.
		{"a mirror is no version file", "scripts/lib/version.sh", "# x\nJIG_VERSION=\"0.51.2\"\n", nil},
		{"scripts/VERSION", "scripts/VERSION", " 0.52.0\r\n", []string{"0.52.0"}},
		{"VERSION", "VERSION", "\n  1.2.3 \n", []string{"1.2.3"}},
		{"package.json that does not parse", "package.json", "{\n  \"name\": \"x\",\n  \"version\": \"2.0.0\",\n}\n", []string{"2.0.0"}},
		{"pyproject", "pyproject.toml", "[tool.x]\nversion = \"9\"\n[ project ] # note\nversion = \"1.0.0\"\n", []string{"1.0.0", ""}},
		{"poetry", "pyproject.toml", "[ tool.poetry ] # c\r\nversion = '1.0.1'\r\n", []string{"", "1.0.1"}},
		{"Cargo", "Cargo.toml", "[package]\nversion = '0.3.0'\n[dependencies]\nversion = \"1\"\n", []string{"0.3.0", ""}},
		{"a dependency of Cargo", "Cargo.toml", "[dependencies]\nversion = \"1\"\n", []string{"", ""}},
		// Beyond Jig: the version of a Cargo workspace, and JSON read as JSON.
		{"Cargo workspace", "Cargo.toml", "[workspace.package]\nversion = \"2.0.0\"\n[package]\nversion.workspace = true\n", []string{"", "2.0.0"}},
		{"a nested version does not hide the top one", "composer.json",
			"{\n  \"repositories\": [{\"package\": {\n    \"version\": \"9.9.9\"\n  }}],\n  \"version\": \"1.0.0\"\n}\n", []string{"1.0.0"}},
		{"one line", "package.json", `{"name":"x","version":"1.4.0"}`, []string{"1.4.0"}},
		{"another case is another key", "package.json", "{\n\"Version\": \"2.0.0\",\n\"version\": \"1.0.0\"\n}", []string{"1.0.0"}},
		{"no version", "package.json", `{"name":"x"}`, []string{""}},
		{"not there", "VERSION", "", []string{""}},
	} {
		got, ok := read(c.file, []byte(c.content))
		if c.want == nil {
			if slices.Contains(Files, c.file) {
				t.Errorf("%s: %s is asked", c.name, c.file)
			}
			continue
		}
		if !ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q %v, not %q", c.name, got, ok, c.want)
		}
	}
}

func packaged(version string) string {
	return "{\n  \"name\": \"example\",\n  \"version\": \"" + version + "\",\n  \"dependencies\": {}\n}\n"
}

func TestARaise(t *testing.T) {
	type files = map[string]Sides
	both := func(before, after string) Sides {
		return Sides{Before: []byte(before), After: []byte(after)}
	}
	raise := func(file, old, now string) Change { return Change{Known: true, File: file, Old: old, New: now} }
	none, unknown := Change{Known: true}, Change{}
	// One line, and no JSON: neither way of reading gives its version.
	broken := `{"version":"2.0.0",}`
	for _, c := range []struct {
		name  string
		files files
		want  Change
	}{
		// The cases of Jig's releaseRaise.
		{"scripts", files{"scripts/VERSION": both("0.33.0\n", "0.34.0\n")}, raise("scripts/VERSION", "0.33.0", "0.34.0")},
		{"composer", files{"composer.json": both(packaged("2.0.0"), packaged("2.0.1"))}, raise("composer.json", "2.0.0", "2.0.1")},
		{"package", files{"package.json": both(packaged("1.4.0"), packaged("1.5.0"))}, raise("package.json", "1.4.0", "1.5.0")},
		{"a later file", files{"VERSION": both("1.0.0\n", "1.0.0\n"), "package.json": both(packaged("1.4.0"), packaged("1.5.0"))},
			raise("package.json", "1.4.0", "1.5.0")},
		{"same", files{"scripts/VERSION": both("0.33.0\n", "0.33.0\n")}, none},
		{"first declared", files{"composer.json": {After: []byte(packaged("0.1.0"))}}, none},
		{"no longer declared", files{"composer.json": {Before: []byte(packaged("0.1.0"))}}, none},
		{"major", files{"VERSION": both("1.2.3\n", "2.0.0\n")}, raise("VERSION", "1.2.3", "2.0.0")},
		{"patch", files{"VERSION": both("0.33.0\n", "0.33.1\n")}, raise("VERSION", "0.33.0", "0.33.1")},
		{"lowered", files{"VERSION": both("1.5.0\n", "1.4.0\n")}, none},
		{"not X.Y.Z", files{"VERSION": both("1.0\n", "1.1\n")}, raise("VERSION", "1.0", "1.1")},
		{"lowered and not X.Y.Z", files{"VERSION": both("1.1\n", "1.0\n")}, raise("VERSION", "1.1", "1.0")},
		{"with a v", files{"VERSION": both("1.0.0\n", "v1.0.0\n")}, none},
		{"with a v and not X.Y.Z", files{"VERSION": both("1.0\n", "v1.0\n")}, raise("VERSION", "1.0", "v1.0")},
		// Jig's ship tests.
		{"pyproject", files{"pyproject.toml": both("[project]\nversion = \"1.0.0\"\n", "[project]\nversion = \"1.1.0\"\n")},
			raise("pyproject.toml", "1.0.0", "1.1.0")},
		{"CRLF", files{"VERSION": both("1.0.0\r\n", "1.1.0\r\n")}, raise("VERSION", "1.0.0", "1.1.0")},
		{"Cargo", files{"Cargo.toml": both("[package]\nversion = \"0.4.0\"\n", "[package]\nversion = \"0.5.0\"\n")},
			raise("Cargo.toml", "0.4.0", "0.5.0")},
		{"a dependency", files{"Cargo.toml": both("[dependencies]\nversion = \"1.0.0\"\n", "[dependencies]\nversion = \"2.0.0\"\n")}, none},
		// Numbers, not text.
		{"ten is newer than nine", files{"VERSION": both("1.9.0", "1.10.0")}, raise("VERSION", "1.9.0", "1.10.0")},
		{"leading zeros", files{"VERSION": both("1.2.3", "1.02.3")}, none},
		{"longer than a number holds", files{"VERSION": both("1.0.99999999999999999998", "1.0.99999999999999999999")},
			raise("VERSION", "1.0.99999999999999999998", "1.0.99999999999999999999")},
		{"the first raised in order", files{"scripts/VERSION": both("1.0.0", "2.0.0"), "package.json": both(packaged("1.0.0"), packaged("1.1.0"))},
			raise("package.json", "1.0.0", "1.1.0")},
		// Beyond Jig.
		{"a nested version", files{"package.json": both("{\n\"a\": {\n\"version\": \"1\"\n},\n\"version\": \"1.0.0\"}", "{\n\"a\": {\n\"version\": \"1\"\n},\n\"version\": \"1.1.0\"}")},
			raise("package.json", "1.0.0", "1.1.0")},
		{"one line", files{"package.json": both(`{"version":"1.4.0"}`, `{"version":"1.5.0"}`)}, raise("package.json", "1.4.0", "1.5.0")},
		{"Cargo workspace", files{"Cargo.toml": both("[workspace.package]\nversion = \"1.0.0\"\n", "[workspace.package]\nversion = \"1.1.0\"\n")},
			raise("Cargo.toml", "1.0.0", "1.1.0")},
		{"Cargo moved to its workspace", files{"Cargo.toml": both("[package]\nversion = \"1.0.0\"\n", "[package]\nversion.workspace = true\n[workspace.package]\nversion = \"2.0.0\"\n")},
			raise("Cargo.toml", "1.0.0", "2.0.0")},
		{"Cargo taken from its workspace", files{"Cargo.toml": both("[package]\nversion = \"1.0.0\"\n[workspace.package]\nversion = \"2.0.0\"\n", "[package]\nversion.workspace = true\n[workspace.package]\nversion = \"2.0.0\"\n")},
			raise("Cargo.toml", "1.0.0", "2.0.0")},
		{"Cargo moved as it was", files{"Cargo.toml": both("[package]\nversion = \"1.0.0\"\n", "[package]\nversion.workspace = true\n[workspace.package]\nversion = \"1.0.0\"\n")}, none},
		{"poetry before the project", files{"pyproject.toml": both("[tool.poetry]\nversion = \"0\"\n[project]\nversion = \"1.0.0\"\n", "[tool.poetry]\nversion = \"0\"\n[project]\nversion = \"2.0.0\"\n")},
			raise("pyproject.toml", "1.0.0", "2.0.0")},
		{"poetry moved to the project", files{"pyproject.toml": both("[tool.poetry]\nversion = \"1.0.0\"\n", "[project]\nversion = \"1.1.0\"\n")},
			raise("pyproject.toml", "1.0.0", "1.1.0")},
		{"after not readable", files{"package.json": both(packaged("1.0.0"), broken)}, unknown},
		{"before not readable", files{"package.json": both(broken, packaged("1.0.0"))}, unknown},
		{"broken without a version", files{"package.json": both("{}", "{,}")}, none},
		{"unreadable", files{"VERSION": {Unreadable: true}}, unknown},
		{"a raise beats not known", files{"VERSION": {Unreadable: true}, "package.json": both(packaged("1.0.0"), packaged("1.1.0"))},
			raise("package.json", "1.0.0", "1.1.0")},
		{"nothing", files{}, none},
	} {
		if got := Compare(c.files); got != c.want {
			t.Errorf("%s: %+v, not %+v", c.name, got, c.want)
		}
	}
}

// The numbers are numbers: ten is later than nine.
func TestALaterNumber(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.9.0", "0.10.0", true}, {"0.10.0", "0.9.0", false}, {"1.0.0", "1.0.0", false}, {"0.0.0", "0.1.0", true},
		{"9.0.0", "10.0.0", true}, {"1.0.9", "1.0.10", true}, {"2.0.0", "1.9.9", false},
		// What is no number is not later than anything.
		{"", "1.0.0", false}, {"1.0.0", "2.0", false}, {"1.0.0", "v2.0.0", false},
	} {
		if got := Later(c.a, c.b); got != c.want {
			t.Errorf("Later(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// A release tag is "vX.Y.Z" and nothing else; 0.0.0 says that there is none yet.
func TestOfATag(t *testing.T) {
	for tag, want := range map[string]string{
		"v0.1.0": "0.1.0", "v10.20.30": "10.20.30",
		"v1.2": "", "v1.2.3-rc1": "", "v1.2.3+a": "", "1.2.3": "", "v01.2.3": "", "v1.02.3": "", "v1.2.3 ": "",
		"v0.0.0": "", "vv1.2.3": "", "v1.2.3.4": "", "next": "", "": "",
	} {
		got, ok := Of(tag)
		if got != want && ok || ok != (want != "") {
			t.Errorf("Of(%q) = %q, %v", tag, got, ok)
		}
	}
	for v, want := range map[string]bool{"0.0.0": true, "1.2.3": true, "v1.2.3": false, "1.2": false, "1.2.3\n": false, "01.0.0": false, "": false} {
		if Valid(v) != want {
			t.Errorf("Valid(%q) = %v", v, !want)
		}
	}
}
