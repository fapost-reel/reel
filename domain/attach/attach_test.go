package attach

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
)

const sha1Like = "0000000000000000000000000000000000000000"

func blob(content string) string { return jigformat.BlobHash(sha1Like, []byte(content)) }

// tree is a commit of a project: its files by path.
type tree map[string]string

func (t tree) Files() map[string]File {
	out := map[string]File{}
	for path, content := range t {
		mode := "100644"
		if target, link := strings.CutPrefix(content, "link:"); link {
			mode, content = "120000", target
		}
		out[path] = File{Mode: mode, Blob: blob(content)}
	}
	return out
}

func (t tree) Read(path string) ([]byte, error) {
	content, ok := t[path]
	if !ok {
		return nil, errors.New("no " + path)
	}
	return []byte(content), nil
}

// apply is the tree the changes make; before gives what a change names by its hash.
func (t tree) apply(changes []Change, before tree) tree {
	out := maps.Clone(t)
	for _, c := range changes {
		switch {
		case c.Mode == "":
			delete(out, c.Path)
		case c.Blob != "":
			out[c.Path] = before[c.Path]
		default:
			out[c.Path] = string(c.Content)
		}
	}
	return out
}

const jigSection = "<!-- jig:begin -->\nUse jig.\n<!-- jig:end -->\n"

const settings = `{
  "env": {
    "MINE": "1"
  },
  "hooks": {
    "PostToolUse": [
      ` + jigGroup + `
    ]
  }
}
`

const codexGroup = `{"matcher":"apply_patch","hooks":[{"type":"command","command":"bash .ai/scripts/jig-check-hook"}]}`

const codexFile = `{"hooks":{"PostToolUse":[` + codexGroup + `]}}`

// withJig is a project Jig is installed in, and files of its own beside Jig's.
func withJig() tree {
	t := tree{
		".ai/scripts/jig":                  "#!/bin/sh\njig\n",
		".ai/templates/AGENTS.md":          "# Agents\n" + jigSection,
		".ai/profiles/go/profile.yaml":     "name: go\n",
		".claude/skills/jig-task/SKILL.md": "task\n",
		".codex/agents/jig-reviewer.toml":  "reader\n",
	}
	names := slices.Sorted(maps.Keys(t))
	list := ""
	for _, path := range names {
		list += blob(t[path]) + " " + path + "\n"
	}
	t[".ai/manifest"] = fmt.Sprintf(`# jig manifest
jig.version: 1.5.0
jig.mode: copy
adapters: [claude, codex]
instructions.section: %s AGENTS.md
hook.claude.check-on-edit: %s .claude/settings.json
hook.codex.check-on-edit: %s .codex/hooks.json
---
%s`, blob("Use jig.\n"), groupHash([]byte(jigGroup)), groupHash([]byte(codexGroup)), list)
	maps.Copy(t, tree{
		"AGENTS.md":                           "# Ours\n\n" + jigSection + "\nOur own rule.\n",
		"CLAUDE.md":                           "@AGENTS.md\n",
		".claude/settings.json":               settings,
		".codex/hooks.json":                   codexFile,
		".claude/skills/ours/SKILL.md":        "ours\n",
		".claude/skills/jig-task/our-note.md": "a note of ours inside Jig's folder\n",
		".ai/scripts/our-tool":                "ours too\n",
		".ai/config.yaml":                     "profiles: [go]\nsomething.new: kept\n",
		".ai/knowledge/RULES.md":              "rules\n",
		".ai/specs/one/spec.md":               "# one\n",
		"main.go":                             "package main\n",
	})
	return t
}

func planned(t *testing.T, of tree) Plan {
	t.Helper()
	p, err := Attach(of)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func gone(before, after tree) (paths []string) {
	for path := range before {
		if _, there := after[path]; !there {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}

func TestAttachingTakesOnlyWhatTheManifestNames(t *testing.T) {
	before := withJig()
	p := planned(t, before)
	if len(p.Questions) != 0 {
		t.Fatalf("asked about %v", p.Questions)
	}
	changes, err := p.Changes(nil)
	if err != nil {
		t.Fatal(err)
	}
	after := before.apply(changes, nil)
	want := []string{".ai/manifest", ".ai/scripts/jig", ".ai/templates/AGENTS.md", ".claude/skills/jig-task/SKILL.md",
		".codex/agents/jig-reviewer.toml", ".codex/hooks.json"}
	if got := gone(before, after); !slices.Equal(got, want) {
		t.Errorf("gone: %v", got)
	}
	touched := []string{"AGENTS.md", ".claude/settings.json"}
	for path, content := range before {
		if now, there := after[path]; there && now != content && !slices.Contains(touched, path) {
			t.Errorf("%s was changed", path)
		}
	}
	if a := after["AGENTS.md"]; !strings.HasPrefix(a, "# Ours\n\n"+ReelBegin+"\n") || !strings.HasSuffix(a, ReelEnd+"\n\nOur own rule.\n") || strings.Contains(a, "jig:begin") {
		t.Errorf("AGENTS.md:\n%s", a)
	}
	if s := after[".claude/settings.json"]; strings.Contains(s, "jig") || !strings.Contains(s, `"MINE": "1"`) {
		t.Errorf("settings.json:\n%s", s)
	}
	for path, part := range map[string]string{
		".mcp.json": `"reel"`, ".codex/config.toml": "[mcp_servers.reel]", RecordPath: `"jig": "1.5.0"`,
		".claude/skills/reel/SKILL.md": "name: reel\n", ".agents/skills/reel/SKILL.md": "name: reel\n",
	} {
		if !strings.Contains(after[path], part) {
			t.Errorf("%s:\n%s", path, after[path])
		}
	}
}

func TestAnEditedFileIsAskedAbout(t *testing.T) {
	edited := map[string]func(tree){
		".ai/scripts/jig":                  func(p tree) { p[".ai/scripts/jig"] += "mine\n" },
		".claude/skills/jig-task/SKILL.md": func(p tree) { p[".claude/skills/jig-task/SKILL.md"] = "link:../ours" },
		"AGENTS.md":                        func(p tree) { p["AGENTS.md"] = strings.Replace(p["AGENTS.md"], "Use jig.", "Use jig, but gently.", 1) },
		".claude/settings.json":            func(p tree) { p[".claude/settings.json"] = strings.Replace(settings, "60", "61", 1) },
		".codex/hooks.json":                func(p tree) { p[".codex/hooks.json"] = strings.Replace(codexFile, "apply_patch", "edit", 1) },
	}
	for path, edit := range edited {
		before := withJig()
		edit(before)
		p := planned(t, before)
		if len(p.Questions) != 1 || p.Questions[0].Path != path || len(p.Questions[0].Now) == 0 {
			t.Errorf("%s: asked %+v", path, p.Questions)
			continue
		}
		if changes, err := p.Changes(nil); !errors.Is(err, ErrUnanswered) || changes != nil {
			t.Errorf("%s: with no answer %v, %v", path, changes, err)
		}
		if _, err := p.Changes(map[string]bool{p.Questions[0].ID: true}); err != nil {
			t.Errorf("%s: with a yes %v", path, err)
		}
		// The yes was to that content.
		before2 := maps.Clone(before)
		switch path {
		case "AGENTS.md":
			before2[path] = strings.Replace(before2[path], "gently", "loudly", 1)
		case ".claude/settings.json":
			before2[path] = strings.Replace(before2[path], "61", "62", 1)
		case ".codex/hooks.json":
			before2[path] = strings.Replace(before2[path], "edit", "editor", 1)
		default:
			before2[path] += "more"
		}
		if _, err := planned(t, before2).Changes(map[string]bool{p.Questions[0].ID: true}); !errors.Is(err, ErrUnanswered) {
			t.Errorf("%s: a yes to another content was taken: %v", path, err)
		}
	}
}

func TestAHookTheManifestDoesNotRecordIsAskedAbout(t *testing.T) {
	before := withJig()
	before[".claude/settings.json"] = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":".ai/scripts/jig-session-hook"}]}]}}`
	if p := planned(t, before); len(p.Questions) != 1 || p.Questions[0].Path != ".claude/settings.json" {
		t.Errorf("asked %+v", p.Questions)
	}
}

func TestAttachingIsRefused(t *testing.T) {
	manifest := func(old, new string) func(tree) {
		return func(p tree) { p[".ai/manifest"] = strings.Replace(p[".ai/manifest"], old, new, 1) }
	}
	line := func(path string) func(tree) {
		return func(p tree) { p[".ai/manifest"] += blob(p[path]) + " " + path + "\n" }
	}
	for name, spoil := range map[string]func(tree){
		"no Jig":              func(p tree) { delete(p, ".ai/manifest") },
		"attached already":    func(p tree) { p[RecordPath] = "{}" },
		"another major":       manifest("1.5.0", "2.0.0"),
		"links":               manifest("copy", "link"),
		"knowledge":           line(".ai/knowledge/RULES.md"),
		"a source":            line("main.go"),
		"a way out":           line(".ai/scripts/../knowledge/RULES.md"),
		"an absolute path":    line("/etc/hosts"),
		"settings by path":    line(".claude/settings.json"),
		"a path twice":        line(".ai/scripts/jig"),
		"broken markers":      func(p tree) { p["AGENTS.md"] += "<!-- jig:begin -->\n" },
		"unreadable settings": func(p tree) { p[".claude/settings.json"] = "// mine\n" + settings },
		"nested config":       func(p tree) { p[".ai/config.yaml"] = "git:\n  flow: direct\n" },
		"a server of theirs":  func(p tree) { p[".mcp.json"] = `{"mcpServers":{"reel":{"command":"mine"}}}` },
		"a skill of theirs":   func(p tree) { p[".claude/skills/reel/SKILL.md"] = "mine\n" },
		"a folder there":      func(p tree) { p[".mcp.json/ours"] = "ours\n" },
		"a link on the way":   func(p tree) { p[".agents"] = "link:elsewhere" },
		"AGENTS.md is a link": func(p tree) { p["AGENTS.md"] = "link:CLAUDE.md" },
		"a codex server":      func(p tree) { p[".codex/config.toml"] = "[mcp_servers.reel]\ncommand = \"reel\"\n" },
		"a quoted server":     func(p tree) { p[".codex/config.toml"] = "[ mcp_servers . \"reel\" ]\n" },
		"its subtable":        func(p tree) { p[".codex/config.toml"] = "[mcp_servers.reel.tools.queue]\n" },
		"an inline table":     func(p tree) { p[".codex/config.toml"] = "mcp_servers = { a = { command = \"a\" } }\n" },
		"a plain table":       func(p tree) { p[".codex/config.toml"] = "[mcp_servers]\nreel = { command = \"a\" }\n" },
	} {
		p := withJig()
		spoil(p)
		if plan, err := Attach(p); !errors.Is(err, ErrRefused) || len(plan.Preview()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyTheRuntimesOfJigAreConnected(t *testing.T) {
	p := withJig()
	p[".ai/manifest"] = strings.Replace(p[".ai/manifest"], "[claude, codex]", "[claude]", 1)
	p[".mcp.json"] = "{\n  \"mcpServers\": {\n    \"other\": {}\n  }\n}\n"
	changes, err := planned(t, p).Changes(nil)
	if err != nil {
		t.Fatal(err)
	}
	after := p.apply(changes, nil)
	if after[".codex/config.toml"] != "" || after[".agents/skills/reel/SKILL.md"] != "" {
		t.Error("Codex was connected")
	}
	if !strings.Contains(after[".mcp.json"], `"other"`) || !strings.Contains(after[".mcp.json"], `"reel"`) {
		t.Errorf(".mcp.json:\n%s", after[".mcp.json"])
	}
}

func TestTheCodexBlockStandsBesideOtherTables(t *testing.T) {
	const own = "model = \"x\"\n\n[mcp_servers.other]\ncommand = \"o\"\n# mcp_servers.reel comes later"
	out, err := putCodex([]byte(own))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), own+"\n") || strings.Count(string(out), "\n[mcp_servers.reel]\n") != 1 {
		t.Errorf("%s", out)
	}
}
