package packages_test

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTheSettingsOfNpmAreReadWithoutNpm(t *testing.T) {
	const registry = "private registry"
	for name, c := range map[string]struct {
		text, why string
		legacy    bool
		ignored   []string
	}{
		"nothing":                {"\n; a note\n# another\n", "", false, nil},
		"the registry":           {"registry = https://registry.npmjs.org/ ; ours", "", false, nil},
		"another registry":       {"registry=https://npm.test/", registry, false, nil},
		"a registry of a scope":  {"@s:registry=https://npm.test/", registry, false, nil},
		"a quoted name":          {`"registry" = "https://npm.test/"`, registry, false, nil},
		"an escaped name":        {`"\u0072egistry" = "https://npm.test/"`, registry, false, nil},
		"a list":                 {"registry[]=https://npm.test/", registry, false, nil},
		"a variable":             {"registry=${REGISTRY}", registry, false, nil},
		"a name by a variable":   {"${NAME}=https://npm.test/", registry, false, nil},
		"an old line break":      {"fund=false\rregistry=https://npm.test/", registry, false, []string{"line 1"}},
		"a later one":            {"registry=https://npm.test/\nregistry=https://registry.npmjs.org/", registry, false, nil},
		"a key":                  {"//registry.npmjs.org/:_authToken=hunter2", registry, false, nil},
		"a key without =":        {"//registry.npmjs.org/:_authToken hunter2", registry, false, nil},
		"a mark of the encoding": {"\ufeffregistry=https://npm.test/", registry, false, nil},
		"a password":             {"_password=hunter2", registry, false, nil},
		"a name of a user":       {"username=hunter2", registry, false, nil},
		"a certificate":          {"certfile=/hunter2", registry, false, nil},
		"a key in a file":        {"keyfile=/hunter2", registry, false, nil},
		"a token":                {"npm_token=hunter2", registry, false, nil},
		"an address alone":       {"//npm.test/:email=hunter2", registry, false, nil},
		"no key at all":          {"auth-type=web\nalways-auth=false\ninit-author-name=hunter2", "", false, []string{"auth-type", "always-auth", "init-author-name"}},
		"an old key":             {"_auth=hunter2", registry, false, nil},
		"peers":                  {"legacy-peer-deps=true", "", true, nil},
		"peers, bare":            {"legacy-peer-deps", "", true, nil},
		"peers off again":        {"legacy-peer-deps=true\nlegacy-peer-deps=false", "", false, nil},
		"peers unclear":          {"legacy-peer-deps=1", "legacy-peer-deps", false, nil},
		"others":                 {"engine-strict=true\nscript-shell=/tmp/hunter2\nhunter2\nhunter2=1", "", false, []string{"engine-strict", "script-shell", "line 3", "line 4"}},
	} {
		t.Run(name, func(t *testing.T) {
			files := shop()
			files[".npmrc"] = &fstest.MapFile{Data: []byte(c.text)}
			l := read(t, files)
			err := l.Refusal()
			if (c.why == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.why) {
				t.Errorf("refusal %v, want %q", err, c.why)
			}
			if c.why == "" && l.LegacyPeers != c.legacy || !slices.Equal(l.Ignored, c.ignored) {
				t.Errorf("legacy peers %v, ignored %q", l.LegacyPeers, l.Ignored)
			}
			if err != nil && strings.Contains(err.Error(), "hunter2") || strings.Contains(strings.Join(l.Ignored, " "), "hunter2") {
				t.Errorf("a value is shown: %v, %q", err, l.Ignored)
			}
		})
	}
}

// npm writes no peer into a lock made with legacy-peer-deps.
func TestAMissingPeerCountsUnlessTheProjectSaysOtherwise(t *testing.T) {
	files := shop()
	edit(t, files, "package-lock.json", `"license": "MIT"`, `"peerDependencies": {"vue": "3"}`)
	if l := read(t, files); !slices.Equal(l.Missing, []string{"vue"}) {
		t.Errorf("missing %q", l.Missing)
	}
	files[".npmrc"] = &fstest.MapFile{Data: []byte("legacy-peer-deps=true")}
	if l := read(t, files); l.Refusal() != nil {
		t.Error(l.Refusal())
	}
}
