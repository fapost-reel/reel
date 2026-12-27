package attach

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bare is a project Jig was never in.
func bare() tree {
	return tree{"package.json": "{}\n", "src/app.js": "app\n", "AGENTS.md": "# Ours\n\nOur own rule.\n", ".gitignore": "node_modules\n.ai/runtime"}
}

func begun(t *testing.T, of tree) Plan {
	t.Helper()
	p, err := Begin(of, "main")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// written are the files of the next commit.
func written(t *testing.T, before tree, p Plan) tree {
	t.Helper()
	changes, err := p.Changes(nil)
	if err != nil {
		t.Fatal(err)
	}
	return before.apply(changes, nil)
}

func kit(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("kit", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestBeginningPutsReelAndAnEmptySkeleton(t *testing.T) {
	before := bare()
	p := begun(t, before)
	after := written(t, before, p)
	for path, want := range map[string]string{
		Glossary:                            kit(t, "knowledge/GLOSSARY.md"),
		Architecture:                        kit(t, "knowledge/ARCHITECTURE.md"),
		Rules:                               kit(t, "knowledge/RULES.md"),
		".ai/profiles/generic/profile.yaml": kit(t, "profiles/generic/profile.yaml"),
		".ai/profiles/node/profile.yaml":    kit(t, "profiles/node/profile.yaml"),
		".reel/process.yaml":                kit(t, "process.yaml"),
		".gitignore":                        "node_modules\n.ai/runtime\n.ai/workspace\n.ai/config.local.yaml\n",
		"CLAUDE.md":                         "@AGENTS.md\n",
	} {
		if after[path] != want {
			t.Errorf("%s is %q", path, after[path])
		}
	}
	if c := after[".ai/config.yaml"]; !strings.Contains(c, "profiles: [generic, node]\n") || !strings.Contains(c, "adapters: [claude, codex]\n") || !strings.Contains(c, "git.base_branch: main\n") {
		t.Errorf("config: %q", c)
	}
	if a := after["AGENTS.md"]; !strings.HasPrefix(a, before["AGENTS.md"]) || !strings.Contains(a, ReelBegin) {
		t.Errorf("AGENTS.md: %q", a)
	}
	for _, path := range []string{claudeSkill, codexSkill, claudeServers, codexConfig, RecordPath} {
		if after[path] == "" {
			t.Errorf("no %s", path)
		}
	}
	if !p.Bare || !slices.Equal(p.Blank, []string{Glossary, Architecture, Rules}) || len(p.Kept) != 0 || len(p.Questions) != 0 {
		t.Errorf("%+v", p)
	}
	if !slices.Equal(p.Profiles, []Found{{"generic", ""}, {"node", "package.json"}}) {
		t.Errorf("profiles: %+v", p.Profiles)
	}
}

func TestAFileTheProjectHasIsNeverWrittenOver(t *testing.T) {
	before := bare()
	own := map[string]string{
		Rules:                            "# Ours\n",
		".ai/config.yaml":                "profiles: [go]\n",
		".ai/profiles/node/profile.yaml": "name: node\n",
		".reel/process.yaml":             "schema: 1\nours: true\n",
		"CLAUDE.md":                      "read AGENTS.md\n",
		".gitignore":                     ".ai/workspace\n.ai/runtime\n.ai/config.local.yaml\n",
	}
	maps.Copy(before, tree(own))
	p := begun(t, before)
	after := written(t, before, p)
	for path, want := range own {
		if after[path] != want {
			t.Errorf("%s is %q", path, after[path])
		}
		if slices.ContainsFunc(p.Preview(), func(c Change) bool { return c.Path == path }) {
			t.Errorf("%s is in the commit", path)
		}
	}
	for _, path := range []string{Rules, ".ai/config.yaml", ".ai/profiles/node/profile.yaml", ".reel/process.yaml"} {
		if !slices.Contains(p.Kept, path) {
			t.Errorf("%s is not named: %v", path, p.Kept)
		}
	}
	if !slices.Equal(p.Blank, []string{Glossary, Architecture}) {
		t.Errorf("blank: %v", p.Blank)
	}
}

func TestChecksAreFoundAsJigFindsThem(t *testing.T) {
	for name, c := range map[string]struct {
		files, list, profiles []string
	}{
		"nothing":          {[]string{"a.txt"}, []string{"generic"}, []string{"generic"}},
		"a base not named": {[]string{"artisan", "composer.json"}, []string{"generic", "laravel"}, []string{"generic", "laravel", "php"}},
		"a base unmatched": {[]string{"artisan"}, []string{"generic", "laravel"}, []string{"generic", "laravel", "php"}},
		"at any depth":     {[]string{"a/b/App.csproj"}, []string{"generic", "dotnet"}, []string{"dotnet", "generic"}},
		"at the top only":  {[]string{"sub/package.json"}, []string{"generic"}, []string{"generic"}},
		"a script":         {[]string{"run.sh"}, []string{"generic", "shell"}, []string{"generic", "shell"}},
		"not another's":    {[]string{"vendor/x/run.sh", "node_modules/a.sh"}, []string{"generic"}, []string{"generic"}},
	} {
		before := tree{}
		for _, f := range c.files {
			before[f] = "x\n"
		}
		p := begun(t, before)
		after := written(t, before, p)
		if config := after[".ai/config.yaml"]; !strings.Contains(config, "profiles: ["+strings.Join(c.list, ", ")+"]\n") {
			t.Errorf("%s: %q", name, config)
		}
		var found []string
		for _, f := range p.Profiles {
			found = append(found, f.Name)
			if after[".ai/profiles/"+f.Name+"/profile.yaml"] != kit(t, "profiles/"+f.Name+"/profile.yaml") {
				t.Errorf("%s: no file of %s", name, f.Name)
			}
		}
		slices.Sort(found)
		if want := slices.Sorted(slices.Values(c.profiles)); !slices.Equal(found, want) {
			t.Errorf("%s: %v", name, found)
		}
	}
}

// The files of Jig's own, where this Mac has it: the copy here is theirs to the byte.
func TestTheKitIsJigsOwn(t *testing.T) {
	home, _ := os.UserHomeDir()
	jig := filepath.Join(home, ".local/share/jig")
	if version, err := os.ReadFile(filepath.Join(jig, "scripts/VERSION")); err != nil || strings.TrimSpace(string(version)) != kitJig {
		t.Skip("Jig " + kitJig + " is not installed here")
	}
	profiles, err := os.ReadDir(filepath.Join(jig, "profiles"))
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{"knowledge/GLOSSARY.md": "templates/knowledge/GLOSSARY.md",
		"knowledge/ARCHITECTURE.md": "templates/knowledge/ARCHITECTURE.md", "knowledge/RULES.md": "templates/knowledge/RULES.md"}
	for _, p := range profiles {
		pairs["profiles/"+p.Name()+"/profile.yaml"] = "profiles/" + p.Name() + "/profile.yaml"
	}
	for ours, theirs := range pairs {
		want, err := os.ReadFile(filepath.Join(jig, theirs))
		if err != nil || kit(t, ours) != string(want) {
			t.Errorf("%s: %v", ours, err)
		}
	}
}

func TestATraceOfJigIsRefused(t *testing.T) {
	for name, files := range map[string]tree{
		"a manifest that is a link":   {".ai/manifest": "link:elsewhere"},
		"a manifest that is a folder": {".ai/manifest/a": "x"},
		"its script":                  {".ai/scripts/jig": "#!/bin/sh\n"},
		"its section":                 {"AGENTS.md": "# Ours\n\n" + jigSection},
		"its hooks":                   {".claude/settings.json": settings},
		"its hooks of codex":          {".codex/hooks.json": codexFile},
		"a skill of its own":          {".claude/skills/jig-task/SKILL.md": "x"},
		"a skill of codex":            {".agents/skills/jig-task/SKILL.md": "x"},
		"Reel already":                {RecordPath: "{}"},
		"a link in the way":           {".ai": "link:elsewhere"},
	} {
		p, err := Begin(files, "main")
		if !errors.Is(err, ErrRefused) || errors.Is(err, ErrNoJig) || len(p.Preview()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyAnEmptyFormIsFilled(t *testing.T) {
	before := bare()
	before[Rules] = "# Ours\n"
	p := begun(t, before)
	for name, knowledge := range map[string]map[string]string{
		"the project's own": {Rules: "# Rules and Invariants\n"},
		"another file":      {"main.go": "# Glossary\n"},
	} {
		if _, err := p.Fill(knowledge); !errors.Is(err, ErrMoved) {
			t.Errorf("%s: %v", name, err)
		}
	}
	text := "# Glossary\n\nOurs.\n"
	filled, err := p.Fill(map[string]string{Glossary: text})
	if err != nil {
		t.Fatal(err)
	}
	if after := written(t, before, filled); after[Glossary] != text || after[Architecture] != kit(t, "knowledge/ARCHITECTURE.md") {
		t.Errorf("%q %q", after[Glossary], after[Architecture])
	}
	// The plan that was shown stays as it was.
	if after := written(t, before, p); after[Glossary] != kit(t, "knowledge/GLOSSARY.md") {
		t.Errorf("the plan was changed: %q", after[Glossary])
	}
}
