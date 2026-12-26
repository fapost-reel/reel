package verify_test

import (
	"maps"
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
