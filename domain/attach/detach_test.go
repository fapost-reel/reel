package attach

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

// attached is a project before and after attaching.
func attached(t *testing.T) (before, after tree) {
	t.Helper()
	before = withJig()
	changes, err := planned(t, before).Changes(nil)
	if err != nil {
		t.Fatal(err)
	}
	return before, before.apply(changes, nil)
}

func detached(t *testing.T, now, before, after tree, yes map[string]bool) tree {
	t.Helper()
	p, err := Detach(now, before, after)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := p.Changes(yes)
	if err != nil {
		t.Fatal(err)
	}
	return now.apply(changes, before)
}

func TestDetachingBringsEveryByteBack(t *testing.T) {
	before, after := attached(t)
	if got := detached(t, after, before, after, nil); !maps.Equal(got, before) {
		t.Errorf("not as before: %v", got)
	}
}

func TestWhatTheTeamChangedSinceStays(t *testing.T) {
	before, after := attached(t)
	now := maps.Clone(after)
	now["AGENTS.md"] += "A rule of today.\n"
	now[".claude/settings.json"] = strings.Replace(now[".claude/settings.json"], `"1"`, `"2"`, 1)
	now[".mcp.json"] = strings.Replace(now[".mcp.json"], `"mcpServers": {`, `"mcpServers": { "other": {},`, 1)
	now[".codex/hooks.json"] = `{"hooks":{"Stop":[]}}`
	now[".codex/config.toml"] += "\n[features]\nx = true\n"
	now["main.go"] = "package other\n"
	now[".ai/knowledge/RULES.md"] = "more rules\n"
	got := detached(t, now, before, after, nil)
	for path, parts := range map[string][]string{
		"AGENTS.md":              {"# Ours\n\n" + jigSection + "\nOur own rule.\nA rule of today.\n"},
		".claude/settings.json":  {`"2"`, ".ai/scripts/jig-check-hook"},
		".codex/hooks.json":      {`"Stop":[]`, ".ai/scripts/jig-check-hook"},
		".mcp.json":              {`"other"`},
		".codex/config.toml":     {"[features]\nx = true\n"},
		"main.go":                {"package other\n"},
		".ai/knowledge/RULES.md": {"more rules\n"},
		".ai/scripts/jig":        {before[".ai/scripts/jig"]},
	} {
		for _, part := range parts {
			if !strings.Contains(got[path], part) {
				t.Errorf("%s:\n%s", path, got[path])
			}
		}
		if path != ".ai/scripts/jig" && strings.Contains(got[path], "reel") {
			t.Errorf("%s still names Reel:\n%s", path, got[path])
		}
	}
	if got[RecordPath] != "" || got[".claude/skills/reel/SKILL.md"] != "" {
		t.Error("something of Reel's is left")
	}
}

func TestAnEditedPartOfReelsIsAskedAbout(t *testing.T) {
	before, after := attached(t)
	for path, edit := range map[string]func(string) string{
		".claude/skills/reel/SKILL.md": func(s string) string { return s + "mine\n" },
		"AGENTS.md":                    func(s string) string { return strings.Replace(s, ReelEnd, "mine\n"+ReelEnd, 1) },
		".mcp.json":                    func(s string) string { return strings.Replace(s, `"mcp"`, `"mcp", "--data", "x"`, 1) },
		".codex/config.toml":           func(s string) string { return strings.Replace(s, `"mcp"`, `"mcp", "--data", "x"`, 1) },
	} {
		now := maps.Clone(after)
		if now[path] = edit(now[path]); now[path] == after[path] {
			t.Fatalf("%s was not edited", path)
		}
		p, err := Detach(now, before, after)
		if err != nil {
			t.Fatal(path, err)
		}
		if len(p.Questions) != 1 || p.Questions[0].Path != path {
			t.Errorf("%s: asked %+v", path, p.Questions)
			continue
		}
		if _, err := p.Changes(nil); !errors.Is(err, ErrUnanswered) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestDetachingIsRefused(t *testing.T) {
	for name, spoil := range map[string]func(tree){
		"not attached":        func(p tree) { delete(p, RecordPath) },
		"a newer record":      func(p tree) { p[RecordPath] = `{"schema":2}` },
		"no JSON":             func(p tree) { p[RecordPath] = `x` },
		"Jig is here":         func(p tree) { p[".ai/manifest"] = "x" },
		"a taken path":        func(p tree) { p[".ai/scripts/jig"] = "ours\n" },
		"a link on the way":   func(p tree) { p[".ai/scripts"] = "link:x" },
		"a folder there":      func(p tree) { p[".ai/scripts/jig/ours.md"] = "ours\n" },
		"a key after ours":    func(p tree) { p[".codex/config.toml"] += "enabled = true\n" },
		"a table of Reel's":   func(p tree) { p[".codex/config.toml"] += "[mcp_servers.reel.tools.queue]\n" },
		"broken markers":      func(p tree) { p["AGENTS.md"] += ReelBegin + "\n" },
		"unreadable servers":  func(p tree) { p[".mcp.json"] = "// mine\n" + p[".mcp.json"] },
		"unreadable settings": func(p tree) { p[".claude/settings.json"] = "// mine\n" },
	} {
		before, now := attached(t)
		after := maps.Clone(now)
		spoil(now)
		if p, err := Detach(now, before, after); !errors.Is(err, ErrRefused) || len(p.Preview()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The commit that attached Reel may hold more than Reel put: a squash of the branch with edits of the
// team on it. Those are the team's, and stay or are asked about.
func TestAnEditMergedWithTheAttachingIsTheTeams(t *testing.T) {
	before, after := attached(t)
	after["AGENTS.md"] += "A rule of the branch.\n"
	after[".claude/settings.json"] = strings.Replace(after[".claude/settings.json"], `"1"`, `"3"`, 1)
	after[".mcp.json"] = strings.Replace(after[".mcp.json"], `"mcpServers": {`, `"mcpServers": { "other": {},`, 1)
	after[".codex/config.toml"] += "\n[features]\nx = true\n"
	got := detached(t, after, before, after, nil)
	for path, want := range map[string]string{
		"AGENTS.md": "# Ours\n\n" + jigSection + "\nOur own rule.\nA rule of the branch.\n", ".claude/settings.json": `"3"`,
		".mcp.json": `"other"`, ".codex/config.toml": "[features]",
	} {
		if !strings.Contains(got[path], want) {
			t.Errorf("%s:\n%s", path, got[path])
		}
	}
	for path, edit := range map[string]string{
		".claude/skills/reel/SKILL.md": after[".claude/skills/reel/SKILL.md"] + "ours\n",
		"AGENTS.md":                    strings.Replace(after["AGENTS.md"], ReelEnd, "ours\n"+ReelEnd, 1),
	} {
		squash := maps.Clone(after)
		squash[path] = edit
		p, err := Detach(squash, before, squash)
		if err != nil || len(p.Questions) != 1 || p.Questions[0].Path != path {
			t.Errorf("%s: asked %+v, %v", path, p.Questions, err)
		}
	}
}

func TestJigsEndMarkerStaysALineOfItsOwn(t *testing.T) {
	before := withJig()
	before["AGENTS.md"] = "# Ours\n" + strings.TrimSuffix(jigSection, "\n")
	changes, err := planned(t, before).Changes(nil)
	if err != nil {
		t.Fatal(err)
	}
	after := before.apply(changes, nil)
	now := maps.Clone(after)
	now["AGENTS.md"] += "Team rule."
	if got := detached(t, now, before, after, nil)["AGENTS.md"]; got != "# Ours\n"+jigSection+"Team rule." {
		t.Errorf("%q", got)
	}
}

// begunAndAttached is a folder without Jig before and after Reel connected it.
func begunAndAttached(t *testing.T, before tree) (tree, tree) {
	t.Helper()
	return before, written(t, before, begun(t, before))
}

func TestDetachingAFolderThatNeverHadJig(t *testing.T) {
	for name, before := range map[string]tree{
		"with files of its own": bare(),
		"with nothing":          {"main.go": "package main\n"},
		"with another server":   {".mcp.json": "{\n  \"mcpServers\": {\n    \"ours\": {}\n  }\n}\n", ".codex/config.toml": "[mcp_servers.ours]\ncommand = \"o\"\n", "CLAUDE.md": "ours\n"},
	} {
		before, after := begunAndAttached(t, before)
		p, err := Detach(after, before, after)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(p.Questions) != 0 || !strings.Contains(strings.Join(p.Notes, " "), "jig init") {
			t.Errorf("%s: %+v", name, p)
		}
		got := detached(t, after, before, after, nil)
		// The knowledge, the settings, the checks and the lines git passes over stay the team's.
		want := maps.Clone(before)
		for path, content := range after {
			if strings.HasPrefix(path, ".ai/") || path == ".gitignore" {
				want[path] = content
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: %v\nwant %v", name, got, want)
		}
	}
}

func TestDetachingLeavesTheTeamsOwnBesideReels(t *testing.T) {
	before, after := begunAndAttached(t, bare())
	now := maps.Clone(after)
	now[".reel/notes.md"] = "ours\n"
	now[".reel/process.yaml"] += "routes: {}\n"
	now["CLAUDE.md"] += "A rule of ours.\n"
	now["AGENTS.md"] += "A rule of today.\n"
	p, err := Detach(now, before, after)
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	yes := map[string]bool{}
	for _, q := range p.Questions {
		asked, yes[q.ID] = append(asked, q.Path), true
	}
	slices.Sort(asked)
	if !slices.Equal(asked, []string{".reel/process.yaml", "CLAUDE.md"}) {
		t.Fatalf("asked: %v", asked)
	}
	if _, err := p.Changes(nil); !errors.Is(err, ErrUnanswered) {
		t.Errorf("without a yes: %v", err)
	}
	got := detached(t, now, before, after, yes)
	if got[".reel/notes.md"] != "ours\n" || got[".reel/process.yaml"] != "" || got["CLAUDE.md"] != "" || got[RecordPath] != "" {
		t.Errorf("%v", got)
	}
	if a := got["AGENTS.md"]; strings.Contains(a, ReelBegin) || !strings.Contains(a, "Our own rule.") || !strings.Contains(a, "A rule of today.") {
		t.Errorf("AGENTS.md: %q", a)
	}
}
