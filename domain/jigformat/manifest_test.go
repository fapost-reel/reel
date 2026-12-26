package jigformat

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const manifest = `# jig manifest. Do not edit by hand; maintained by ` + "`jig init` and `jig upgrade`" + `.
jig.version: 1.5.0
jig.source: global
jig.mode: copy
installed_at: 2026-12-24
adapters: [claude, codex]
instructions.section: 16dddbd3bf0b114ae1af9db9e416f46fc399963c AGENTS.md
hook.claude.check-on-edit: 59a646b84c2dd44eff127619f4f5f242c436f933 .claude/settings.json
---
3f5156a1be195af5e461cda2cc1866cebc790382 .ai/scripts/jig
bc80560fad66ca670bdfbd1e5c973a024d4d0325 .ai/scripts/with a space
`

// Jig strips the CR of every line, so one manifest reads the same with either ending.
func TestAManifestReadsAsJigReadsIt(t *testing.T) {
	for _, text := range []string{manifest, strings.ReplaceAll(manifest, "\n", "\r\n"), strings.TrimSuffix(manifest, "\n")} {
		m, err := ParseManifest([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if m.Version != "1.5.0" || m.Mode != "copy" || strings.Join(m.Adapters, " ") != "claude codex" {
			t.Errorf("the header: %+v", m)
		}
		if m.Section != (ManifestFile{"16dddbd3bf0b114ae1af9db9e416f46fc399963c", "AGENTS.md"}) {
			t.Errorf("the section: %+v", m.Section)
		}
		if len(m.Hooks) != 1 || m.Hooks[0] != (ManifestFile{"59a646b84c2dd44eff127619f4f5f242c436f933", ".claude/settings.json"}) {
			t.Errorf("the hooks: %+v", m.Hooks)
		}
		if len(m.Files) != 2 || m.Files[1].Path != ".ai/scripts/with a space" {
			t.Errorf("the files: %+v", m.Files)
		}
	}
}

func TestAManifestOfAnotherMajorVersionIsRefused(t *testing.T) {
	for _, version := range []string{"2.0.0", "0.51.2", "10.1.0", "1", "", "next"} {
		_, err := ParseManifest([]byte(strings.Replace(manifest, "1.5.0", version, 1)))
		if !errors.Is(err, ErrUnknownFormat) {
			t.Errorf("%q: %v", version, err)
		}
	}
	for _, version := range []string{"1.0.0", "1.12.3+278958c"} {
		if _, err := ParseManifest([]byte(strings.Replace(manifest, "1.5.0", version, 1))); err != nil {
			t.Errorf("%q: %v", version, err)
		}
	}
	for _, text := range []string{"jig.version: 1.5.0\n", manifest + "nohash\n"} {
		if _, err := ParseManifest([]byte(text)); err == nil {
			t.Errorf("read: %q", text)
		}
	}
}

// The manifest of this repository names the section and the hooks as they stand here.
func TestTheSectionHashIsJigs(t *testing.T) {
	kept, err := os.ReadFile("../../.ai/manifest")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(kept)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := os.ReadFile("../../AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	s, err := FindSection(agents, JigBegin, JigEnd)
	if err != nil || !s.Found {
		t.Fatal(s.Found, err)
	}
	if got := BlobHash(m.Section.Hash, s.Inside()); got != m.Section.Hash {
		t.Errorf("the section hashes to %s, Jig wrote %s", got, m.Section.Hash)
	}
}

func TestASectionIsFoundAsJigFindsIt(t *testing.T) {
	const own = "# Our own title\n<!-- jig:begin -->\none\ntwo\n<!-- jig:end -->\n\ntail with no newline"
	for _, text := range []string{own, strings.ReplaceAll(own, "\n", "\r\n"), strings.Replace(own, "begin -->", "begin --> \t", 1)} {
		s, err := FindSection([]byte(text), JigBegin, JigEnd)
		if err != nil || !s.Found {
			t.Fatalf("%q: %v", text, err)
		}
		if got := string(s.Inside()); got != "one\ntwo\n" {
			t.Errorf("inside %q", got)
		}
		if got := string(s.Head) + string(s.Whole) + string(s.Tail); got != text {
			t.Errorf("the parts make %q", got)
		}
	}
	for _, text := range []string{"", "# Our own rules\n", "text <!-- jig:begin -->\n"} {
		if s, err := FindSection([]byte(text), JigBegin, JigEnd); err != nil || s.Found {
			t.Errorf("%q: %v %v", text, s.Found, err)
		}
	}
	for _, text := range []string{
		"<!-- jig:begin -->\na\n<!-- jig:begin -->\nb\n<!-- jig:end -->\n",
		"<!-- jig:begin -->\na\n", "<!-- jig:end -->\na\n<!-- jig:begin -->\n",
	} {
		if _, err := FindSection([]byte(text), JigBegin, JigEnd); !errors.Is(err, ErrBrokenSection) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
