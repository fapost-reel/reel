package verify_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

const nodeManifest = ".ai/profiles/node/profile.yaml"

// asked are the versions the files ask for, of a project with the profile node in its tree.
func asked(t *testing.T, profiles []string, files map[string]string, links ...string) []verify.Asked {
	t.Helper()
	all := map[string]string{nodeManifest: "name: node\nchecks: [tests, lint, typecheck]\n"}
	maps.Copy(all, files)
	got, err := verify.Programs(profiles, &project{files: all, links: links})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func engines(node string) map[string]string {
	return map[string]string{"package.json": `{"engines": {"node": "` + node + `"}, "scripts": {"test": "node t.js"}}`}
}

// tested is a project with a test script and the other files.
func tested(files map[string]string) map[string]string {
	out := map[string]string{"package.json": `{"scripts": {"test": "node t.js"}}`}
	maps.Copy(out, files)
	return out
}

// The ranges are npm's. A version that fits is never told as another, and one is "old" only when it is
// below everything the range takes.
func TestARangeOfNpmIsReadAsNpmReadsIt(t *testing.T) {
	const fits, another, old = "fits", "another", "old"
	for _, c := range []struct{ wants, has, want string }{
		{">=22.12", "v22.12.0", fits}, {">=22.12", "v22.11.9", old}, {">= 22.12.0", "v26.9.0", fits}, {">=v18", "v18.0.0", fits},
		{"^20.19.0 || >=22.12.0", "v20.19.4", fits}, {"^20.19.0 || >=22.12.0", "v22.3.0", another}, {"^20.19.0||>=22.12.0", "v18.20.0", old},
		{">=18 <21", "v20.1.0", fits}, {">=18 <21", "v21.0.0", another}, {">=18 <21", "v16.0.0", old},
		{"18 - 20", "v20.99.1", fits}, {"18 - 20", "v21.0.0", another}, {"18.2 - 20.1.0", "v18.1.0", old},
		{"20", "v20.5.1", fits}, {"20", "v21.0.0", another}, {"20.x", "v20.5.1", fits}, {"20.X.x", "v19.9.9", old}, {"=20.1.0", "v20.1.1", another},
		{"~20.1", "v20.1.9", fits}, {"~20.1", "v20.2.0", another}, {"~>20", "v20.9.0", fits}, {"~20.1.3", "v20.1.2", old},
		{"^20.1", "v20.9.9", fits}, {"^20.1", "v21.0.0", another}, {"^0.10.3", "v0.11.0", another}, {"^0.10.3", "v0.10.9", fits}, {"^0", "v0.12.0", fits},
		{">20", "v20.9.9", old}, {">20", "v21.0.0", fits}, {">20.1.1", "v20.1.2", fits}, {"<=20", "v20.9.9", fits}, {"<20", "v20.0.0", another},
		{"*", "v4.0.0", fits}, {"x", "v4.0.0", fits}, {">=0.10.0", "v0.9.0", old}, {">=20 || *", "v4.0.0", fits},
		{">=22", "v23.0.0-nightly20241015", fits},
	} {
		all := asked(t, []string{"node"}, engines(c.wants))
		if len(all) != 1 {
			t.Errorf("%q asks for %d versions", c.wants, len(all))
			continue
		}
		line, held := verify.Unmet(all, c.has, true, false)
		got := map[[2]bool]string{{false, false}: fits, {true, false}: another, {true, true}: old}[[2]bool{line != "", held}]
		if got != c.want {
			t.Errorf("%s for %q: %s (%q), want %s", c.has, c.wants, got, line, c.want)
		}
	}
}

// What is not understood asks for nothing, and an answer that is no version is no reason to stop.
func TestADoubtAsksForNothing(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no files":            nil,
		"no engines":          {"package.json": `{"name": "x"}`},
		"no Node in them":     {"package.json": `{"engines": {"npm": ">=10"}}`},
		"a list":              {"package.json": `{"engines": ["node >= 20"]}`},
		"a number":            {"package.json": `{"engines": {"node": 20}}`},
		"no JSON":             {"package.json": `{"engines": {"node": ">=20"}`},
		"an empty range":      engines(""),
		"a tag":               engines("latest"),
		"half a range":        engines(">=20 || lts"),
		"a prerelease":        engines(">=20.0.0-rc.1"),
		"a very long number":  engines(">=99999999999999999999"),
		"the newest LTS":      {".nvmrc": "lts/*\n"},
		"an LTS by its name":  {".nvmrc": "lts/iron\n"},
		"whatever is there":   {".node-version": "system"},
		"a range in a pin":    {".nvmrc": ">=20"},
		"an empty pin":        {".nvmrc": "\n# nothing\n"},
		"a package below":     {"web/package.json": `{"engines": {"node": ">=20"}}`},
		"a command in a file": {".nvmrc": "20; touch /tmp/x"},
	} {
		if got := asked(t, []string{"node"}, files); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := asked(t, []string{"node"}, map[string]string{".nvmrc": "22"}, ".nvmrc"); len(got) != 0 {
		t.Errorf("behind a link: %+v", got)
	}
	for _, said := range []string{"", "unknown option --version", "v20"} {
		if line, held := verify.Unmet(asked(t, []string{"node"}, engines(">=22")), said, true, false); line != "" || held {
			t.Errorf("%q: %q %v", said, line, held)
		}
	}
	if line, held := verify.Unmet(nil, "", false, false); line != "" || held {
		t.Errorf("nothing asked: %q %v", line, held)
	}
}

// A person reads both versions and the file. No run is held where the version may do.
func TestWhatIsToldNamesBothVersionsAndTheFile(t *testing.T) {
	both := func(range_, pin string) map[string]string {
		files := engines(range_)
		files[".nvmrc"] = pin
		return files
	}
	locked := func(lock string) map[string]string {
		files := engines(">=22")
		files[lock] = ""
		return files
	}
	for name, c := range map[string]struct {
		files    map[string]string
		profiles []string
		link     string
		said     string
		missing  bool
		// narrowed has the checks run only what the change reaches.
		narrowed bool
		want     string
		held     bool
	}{
		"older":                    {files: engines(">=22.12"), said: "v18.19.0", want: "the project asks for Node >=22.12 (engines.node in package.json), and the sandbox finds 18.19.0", held: true},
		"none":                     {files: tested(map[string]string{".nvmrc": "v22\n"}), missing: true, want: "the project asks for Node v22 (.nvmrc), and the sandbox finds none", held: true},
		"any, and none":            {files: engines("*"), missing: true, want: "the project asks for Node * (engines.node in package.json), and the sandbox finds none", held: true},
		"an older major pinned":    {files: tested(map[string]string{".node-version": "# ours\n 22.1.0 # LTS\n"}), said: "v20.5.0", want: "the project asks for Node 22.1.0 (.node-version), and the sandbox finds 20.5.0", held: true},
		"a newer major pinned":     {files: tested(map[string]string{".nvmrc": "20"}), said: "v26.1.0", want: "the project asks for Node 20 (.nvmrc), and the sandbox finds 26.1.0"},
		"a little older":           {files: tested(map[string]string{".nvmrc": "20.11.1"}), said: "v20.9.0", want: "the project asks for Node 20.11.1 (.nvmrc), and the sandbox finds 20.9.0"},
		"a little newer":           {files: tested(map[string]string{".nvmrc": "20.11.1"}), said: "v20.19.0"},
		"the range takes it":       {files: both(">=18", "22"), said: "v20.1.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.1.0"},
		"both fit":                 {files: both(">=18", "22"), said: "v22.1.0"},
		"older than both":          {files: both(">=22", "20"), said: "v18.1.0", want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 18.1.0", held: true},
		"the pin takes it":         {files: both(">=22", "20"), said: "v20.1.0", want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 20.1.0"},
		"one of two pins takes it": {files: tested(map[string]string{".nvmrc": "22", ".node-version": "20"}), said: "v20.5.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.5.0"},
		"the other pin takes it":   {files: tested(map[string]string{".nvmrc": "20", ".node-version": "22"}), said: "v20.5.0", want: "the project asks for Node 22 (.node-version), and the sandbox finds 20.5.0"},
		"beside a range not read":  {files: both(">=20.0.0-0", "22"), said: "v20.19.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.19.0"},
		"beside a pin not read":    {files: both(">=22", "lts/*"), said: "v20.19.0", want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 20.19.0"},
		"older, checks narrowed":   {files: engines(">=22"), said: "v20.19.0", narrowed: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 20.19.0"},
		"none, checks narrowed":    {files: engines(">=22"), missing: true, narrowed: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds none", held: true},
		"beside a link":            {files: both(">=22", "20"), link: ".nvmrc", said: "v20.19.0", want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 20.19.0"},
		"beside a list of engines": {files: map[string]string{"package.json": `{"engines": ["node >=18"], "scripts": {"test": "node t.js"}}`, ".nvmrc": "22"}, said: "v20.19.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.19.0"},
		"beside a number":          {files: map[string]string{"package.json": `{"engines": {"node": 20}, "scripts": {"test": "node t.js"}}`, ".nvmrc": "22"}, said: "v20.19.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.19.0"},
		"beside engines of others": {files: map[string]string{"package.json": `{"engines": {"npm": ">=10"}, "scripts": {"test": "node t.js"}}`, ".nvmrc": "22"}, said: "v20.19.0", want: "the project asks for Node 22 (.nvmrc), and the sandbox finds 20.19.0", held: true},
		"none, narrowed, on pnpm":  {files: locked("pnpm-lock.yaml"), missing: true, narrowed: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds none"},
		"none, narrowed, on yarn":  {files: locked("yarn.lock"), missing: true, narrowed: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds none"},
		"none, on pnpm":            {files: locked("pnpm-lock.yaml"), missing: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds none", held: true},
		"none, beside a doubt":     {files: both("latest", "22"), missing: true, want: "the project asks for Node 22 (.nvmrc), and the sandbox finds none", held: true},
		"no check needs it":        {files: engines(">=22"), profiles: []string{"go"}, said: "v18.0.0", want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds 18.0.0"},
		"none, and no need of it":  {files: engines(">=22"), profiles: []string{"generic"}, missing: true, want: "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds none"},
	} {
		profiles := c.profiles
		if profiles == nil {
			profiles = []string{"node"}
		}
		line, held := verify.Unmet(asked(t, profiles, c.files, c.link), c.said, !c.missing, c.narrowed)
		if line != c.want || held != c.held {
			t.Errorf("%s: %q, held %v", name, line, held)
		}
	}
	long, _ := verify.Unmet(asked(t, []string{"node"}, engines(">=22"+strings.Repeat(" || >=22", 500))), "v18.0.0", true, false)
	if !strings.Contains(long, "…") || len(long) > 200 {
		t.Errorf("a long range is told whole: %d bytes", len(long))
	}
}

// The checks need Node when one of the profile node starts it. Where that is not certain nobody is held.
func TestNodeIsNeededWhereACheckStartsIt(t *testing.T) {
	const table = "name: node\nchecks: [tests, lint]\nchecks.tests.full: []\nchecks.lint.full: []\n"
	layer := func(rest string) map[string]string {
		return map[string]string{".ai/profiles/shop/profile.yaml": "name: shop\nextends: node\n" + rest, nodeManifest: table}
	}
	scripts := func(text string) map[string]string {
		return map[string]string{"package.json": `{"engines": {"node": ">=22"}, "scripts": {` + text + `}}`}
	}
	for name, c := range map[string]struct {
		profiles []string
		files    map[string]string
		want     bool
	}{
		"itself":                   {[]string{"generic", "node"}, nil, true},
		"lint alone":               {[]string{"node"}, scripts(`"lint": "eslint ."`), true},
		"below another":            {[]string{"shop"}, layer(""), true},
		"one check is dropped":     {[]string{"shop"}, layer("checks.lint.drop: true\n"), true},
		"its one check is dropped": {[]string{"shop"}, layer("checks.tests.drop: true\n"), false},
		"not in the stack":         {[]string{"go"}, layer(""), false},
		"a stack in error":         {[]string{"node", "shop"}, map[string]string{".ai/profiles/shop/profile.yaml": "name: shop\nextends: gone\n"}, false},
		"Bun by its lock":          {[]string{"node"}, map[string]string{"bun.lock": ""}, false},
		"no profile at all":        {nil, nil, false},
		"only a build":             {[]string{"go", "node"}, scripts(`"build": "vite build", "dev": "vite"`), false},
		"covered by another":       {[]string{"php", "node"}, map[string]string{".ai/profiles/php/profile.yaml": "name: php\nchecks: [tests]\ncovers: [node:tests]\n"}, false},
		"covered through a layer": {[]string{"e2e", "shop"}, map[string]string{".ai/profiles/shop/profile.yaml": "name: shop\nextends: node\n",
			".ai/profiles/e2e/profile.yaml": "name: e2e\nchecks: [tests]\ncovers: [shop:tests]\n", ".ai/profiles/e2e/verify.sh": "#!/bin/sh\n"}, false},
		"a cover of another's":      {[]string{"e2e", "node"}, map[string]string{".ai/profiles/e2e/profile.yaml": "name: e2e\nchecks: [tests]\ncovers: [php:tests, node:lint]\n"}, true},
		"a script of the project's": {[]string{"node"}, map[string]string{".ai/profiles/node/verify.sh": "#!/bin/sh\n"}, false},
		"a command of its own":      {[]string{"node"}, map[string]string{nodeManifest: "name: node\nchecks: [tests]\nchecks.tests.command: [make, test]\n"}, false},
	} {
		files := engines(">=22")
		maps.Copy(files, c.files)
		all := asked(t, c.profiles, files)
		if len(all) != 1 || all[0].Needed != c.want || all[0].Program != "node" {
			t.Errorf("%s: %+v", name, all)
		}
	}
	// A pin of a project without a package.json is of nothing that Reel starts.
	if all := asked(t, []string{"node"}, map[string]string{".nvmrc": "22"}); len(all) != 1 || all[0].Needed {
		t.Errorf("no package.json: %+v", all)
	}
}

// The profiles as Jig installs them, as far as the question of a version reads them.
const (
	phpManifest = ".ai/profiles/php/profile.yaml"
	phpProfile  = "name: php\nchecks: [tests, static, style, manifest]\nchecks.tests.narrowed: {selection}\n" +
		"checks.static.full: analyse --no-progress\nchecks.style.full: --test\nchecks.manifest.command: composer\n" +
		"checks.manifest.full: validate --no-check-publish\n"
	laravelManifest = ".ai/profiles/laravel/profile.yaml"
	laravelProfile  = "name: laravel\nextends: php\nchecks.tests.command: php artisan test\n"
)

// composed is a project of Composer whose tests are phpunit's.
func composed(php string) map[string]string {
	return map[string]string{
		phpManifest:     phpProfile,
		"composer.json": `{"require": {"php": "` + php + `"}, "require-dev": {"phpunit/phpunit": "^11"}}`,
	}
}

// only are those asked of one program.
func only(all []verify.Asked, program string) (out []verify.Asked) {
	for _, a := range all {
		if a.Program == program {
			out = append(out, a)
		}
	}
	return out
}

func judged(t *testing.T, all []verify.Asked, has string) string {
	t.Helper()
	line, held := verify.Unmet(all, has, true, false)
	return map[[2]bool]string{{false, false}: "fits", {true, false}: "another", {true, true}: "old"}[[2]bool{line != "", held}]
}

// require.php is Composer's grammar, which differs from npm's in what a tilde, a bare version, ">" and
// "<=" take. The cases are Jig's (next/ts/test/hostruntime-constraints.test.ts), and where Reel
// differs from it the answer here is Reel's.
func TestAConditionOfComposerIsReadAsComposerReadsIt(t *testing.T) {
	const fits, another, old = "fits", "another", "old"
	for _, c := range []struct{ wants, has, want string }{
		{"^8.4", "8.2.12", old}, {"^8.4", "8.4.1", fits}, {"^8.4", "9.0.0", another},
		{">=8.2 <8.5", "8.3.0", fits}, {">=8.2 <8.5", "8.5.0", another}, {">=8.2,<8.5", "8.5.0", another}, {">=8.2, <8.5", "8.1.0", old},
		{"^8.4 || ^8.2", "8.2.0", fits}, {"^8.4 | ^8.2", "7.4.0", old}, {"^7.4|^8.2", "8.0.0", another},
		{"8.2.*", "8.2.9", fits}, {"8.2.*", "8.3.0", another}, {"8.x", "8.9.0", fits}, {"*", "5.6.0", fits}, {"^0.2.3", "0.2.5", fits}, {"^0.2.3", "0.3.0", another},
		{"~8", "8.4.0", fits}, {"~8", "9.0.0", another}, {"~8.2", "8.4.0", fits}, {"~8.2", "9.0.0", another}, {"~8.2", "8.1.9", old},
		{"~8.2.1", "8.2.9", fits}, {"~8.2.1", "8.3.0", another},
		{"8.2", "8.2.0", fits}, {"8.2", "8.2.1", another}, {"=8.2.3", "8.2.3", fits}, {"v8.2.0", "8.2.0", fits},
		{">8.1", "8.1.1", fits}, {">8.1", "8.1.0", old}, {"<=8.2", "8.2.0", fits}, {"<=8.2", "8.2.1", another}, {">= 8.2", "8.2.0", fits}, {"<8.3", "8.3.0", another},
		{"8.1 - 8.3", "8.3.9", fits}, {"8.1 - 8.3", "8.4.0", another}, {"8.1 - 8.3", "8.0.0", old},
	} {
		all := asked(t, []string{"php"}, composed(c.wants))
		if len(all) != 1 || all[0].Program != "php" || all[0].Where != "require.php in composer.json" {
			t.Errorf("%q: %+v", c.wants, all)
			continue
		}
		if got := judged(t, all, "PHP "+c.has+" (cli) (built: Jan  2 2026 10:00:00) (NTS)"); got != c.want {
			t.Errorf("%s for %q: %s, want %s", c.has, c.wants, got, c.want)
		}
	}
	line, held := verify.Unmet(asked(t, []string{"php"}, composed("^8.4")), "PHP 8.2.12 (cli)", true, false)
	if line != "the project asks for PHP ^8.4 (require.php in composer.json), and the sandbox finds 8.2.12" || !held {
		t.Errorf("%q %v", line, held)
	}
	// What is not understood asks for nothing, an alternative of its among others that are.
	for _, wants := range []string{"", "dev-main", "^8.4@dev", "8.1.*@dev", "8.2.0-dev", "~>8.2", "!=8.1", ">=8.*", "^8.x", "~8.*", "^8.4 ||", "| ^8.4", "^8.4 || dev-main", "8.1 8.2 -", ">= "} {
		if got := only(asked(t, []string{"php"}, composed(wants)), "php"); len(got) != 0 {
			t.Errorf("%q asks for %+v", wants, got)
		}
	}
	for _, text := range []string{`{"require": []}`, `{"require": {"php": 8}}`, `{"require": {"php": ">=8"}`, `{"require": {"ext-json": "*"}}`} {
		if got := asked(t, []string{"php"}, map[string]string{phpManifest: phpProfile, "composer.json": text}); len(got) != 0 {
			t.Errorf("%s: %+v", text, got)
		}
	}
}

// .python-version names the version people work with: its minor version from there on, or its major
// where that is all it names. Another one is told and holds no run, since the checks run on the
// project's own environment.
func TestAPythonVersionFileIsOnlyTold(t *testing.T) {
	python := func(text string) []verify.Asked {
		return asked(t, []string{"python"}, map[string]string{".python-version": text})
	}
	for _, c := range []struct{ wants, has, want string }{
		{"3.12", "3.12.3", "fits"}, {"3.12", "3.11.3", "another"}, {"3.12", "3.13.0", "another"},
		{"3.12.3", "3.12.3", "fits"}, {"3.12.3", "3.12.4", "fits"}, {"3.12.3", "3.12.2", "another"},
		{"3", "3.14.0", "fits"}, {"3", "2.7.18", "another"}, {"# ours\n 3.12 # LTS\n", "3.12.0", "fits"},
	} {
		all := python(c.wants)
		if len(all) != 1 || all[0].Program != "python3" || all[0].Needed {
			t.Errorf("%q: %+v", c.wants, all)
			continue
		}
		if got := judged(t, all, "Python "+c.has); got != c.want {
			t.Errorf("%s for %q: %s, want %s", c.has, c.wants, got, c.want)
		}
	}
	line, held := verify.Unmet(python("3.12"), "", false, false)
	if line != "the project asks for Python 3.12 (.python-version), and the sandbox finds none" || held {
		t.Errorf("%q %v", line, held)
	}
	for _, text := range []string{"pypy3.10-7.3.12", "my-env", "system", "3.12 3.11", "3.12-dev", "3.13t", ""} {
		if got := python(text); len(got) != 0 {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

// A doubt about one program says nothing of another, and the programs stand in one order.
func TestADoubtIsOfItsOwnProgram(t *testing.T) {
	files := composed("^8.4")
	files["package.json"] = `{"engines": {"node": "latest"}, "scripts": {"test": "node t.js"}}`
	files[".nvmrc"] = "22"
	files[".python-version"] = "3.12"
	all := asked(t, []string{"node", "php"}, files)
	var programs []string
	for _, a := range all {
		programs = append(programs, a.Program)
	}
	if !slices.Equal(programs, []string{"node", "php", "python3"}) {
		t.Fatalf("asked %q", programs)
	}
	if got := judged(t, only(all, "php"), "PHP 8.1.0"); got != "old" {
		t.Errorf("an old PHP beside a doubt of Node's: %s", got)
	}
	if got := judged(t, only(all, "node"), "v18.0.0"); got != "another" {
		t.Errorf("an old Node beside its own doubt: %s", got)
	}

	files = composed("dev-main")
	files["package.json"] = `{"engines": {"node": ">=22"}, "scripts": {"test": "node t.js"}}`
	for name, got := range map[string][]verify.Asked{
		"a condition not read": asked(t, []string{"node", "php"}, files),
		"a link":               asked(t, []string{"node", "php"}, files, "composer.json", ".python-version"),
	} {
		if len(got) != 1 || judged(t, got, "v18.0.0") != "old" {
			t.Errorf("%s of PHP's silences Node: %+v", name, got)
		}
	}
}

// PHP is certain to start where a tool of the profile php's is one composer.json names, unless the
// check may not run, or runs by something else.
func TestPHPIsNeededWhereACheckStartsIt(t *testing.T) {
	require := func(dev string) string {
		return `{"require": {"php": "^8.4"}, "require-dev": {` + dev + `}}`
	}
	tests := require(`"phpunit/phpunit": "^11"`)
	layer := func(rest string) map[string]string {
		return map[string]string{".ai/profiles/shop/profile.yaml": "name: shop\nextends: php\n" + rest}
	}
	for name, c := range map[string]struct {
		profiles []string
		composer string
		files    map[string]string
		want     bool
	}{
		"phpunit":              {[]string{"generic", "php"}, tests, nil, true},
		"pest":                 {[]string{"php"}, require(`"pestphp/pest": "^3"`), nil, true},
		"phpstan alone":        {[]string{"php"}, require(`"phpstan/phpstan": "^2"`), nil, true},
		"larastan alone":       {[]string{"php"}, require(`"larastan/larastan": "^3"`), nil, true},
		"pint alone":           {[]string{"php"}, require(`"laravel/pint": "^1"`), nil, true},
		"a tool among require": {[]string{"php"}, `{"require": {"php": "^8.4", "laravel/pint": "^1"}}`, nil, true},
		"no tool named":        {[]string{"php"}, require(`"mockery/mockery": "^1"`), nil, false},
		"artisan":              {[]string{"laravel"}, tests, map[string]string{laravelManifest: laravelProfile}, true},
		"a layer":              {[]string{"shop"}, tests, layer(""), true},
		"not in the stack":     {[]string{"node"}, tests, nil, false},
		"dropped":              {[]string{"shop"}, tests, layer("checks.tests.drop: true\n"), false},
		"another one dropped":  {[]string{"shop"}, tests, layer("checks.style.drop: true\n"), true},
		"covered":              {[]string{"e2e", "php"}, tests, map[string]string{".ai/profiles/e2e/profile.yaml": "name: e2e\nchecks: [tests]\ncovers: [php:tests]\n", ".ai/profiles/e2e/verify.sh": "#!/bin/sh\n"}, false},
		"a command of its own": {[]string{"shop"}, tests, layer("checks.tests.command: make test\n"), false},
		"a script":             {[]string{"php"}, tests, map[string]string{".ai/profiles/php/verify.sh": "#!/bin/sh\n"}, false},
		"a stack in error":     {[]string{"php", "shop"}, tests, map[string]string{".ai/profiles/shop/profile.yaml": "name: shop\nextends: gone\n"}, false},
	} {
		files := map[string]string{phpManifest: phpProfile, "composer.json": c.composer}
		maps.Copy(files, c.files)
		all := asked(t, c.profiles, files)
		if len(all) != 1 || all[0].Needed != c.want {
			t.Errorf("%s: %+v", name, all)
		}
	}
	// With the full set left to CI the change may start no PHP, and nothing else of it needs PHP.
	all := asked(t, []string{"php"}, composed("^8.4"))
	for _, found := range []bool{true, false} {
		if line, held := verify.Unmet(all, "PHP 8.1.0", found, true); line == "" || held {
			t.Errorf("narrowed, found %v: %q %v", found, line, held)
		}
	}
	if line, held := verify.Unmet(all, "", false, false); line == "" || !held {
		t.Errorf("no PHP at all: %q %v", line, held)
	}
}

// PHP warns before it says its version, and a path in a warning holds numbers that are no version.
func TestAVersionIsReadOnlyWhereALineBeginsWithIt(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		said  string
	}{
		"a warning with a path": {composed("^8.4"), "Warning: PHP Startup: Unable to load '/opt/homebrew/Cellar/php/8.1.2/x.so' in Unknown on line 0"},
		"a warning of PHP's":    {composed("^8.4"), "PHP Warning:  Module 8.1.2 is already loaded"},
		"a path first":          {engines(">=22"), "/usr/lib/node/18.0.0/x: deprecated"},
	} {
		if line, held := verify.Unmet(asked(t, []string{"node", "php"}, c.files), c.said, true, false); line != "" || held {
			t.Errorf("%s: %q %v", name, line, held)
		}
	}
}
