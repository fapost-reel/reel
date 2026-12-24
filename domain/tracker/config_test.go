package tracker

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const good = `---
command: [tracker-mcp, --read-only, "a, b"]
tools: [get_issue, get-comments]
hosts:
  - tracker.example.com
reads: [~/.config/tracker-mcp]
---

Read the issue with get_issue.
`

func TestTheTrackersFileIsRead(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Command, []string{"tracker-mcp", "--read-only", "a, b"}) || !slices.Equal(c.Tools, []string{"get_issue", "get-comments"}) ||
		!slices.Equal(c.Hosts, []string{"tracker.example.com"}) || !slices.Equal(c.Reads, []string{"~/.config/tracker-mcp"}) ||
		c.Instruction != "Read the issue with get_issue." {
		t.Errorf("%+v", c)
	}
	for _, command := range []string{"/opt/bin/t", "~/bin/t"} {
		if _, err := Parse([]byte("---\ncommand: [" + command + "]\ntools: [get]\n---\nRead.\n")); err != nil {
			t.Errorf("%s: %v", command, err)
		}
	}
}

func TestATrackersFileThatIsRefused(t *testing.T) {
	// Each case is the good file with one line put in the place of another.
	for _, c := range []struct{ old, new, says string }{
		{"command: [tracker-mcp", "command: [./tracker-mcp", "command"},
		{"command: [tracker-mcp", "command: [bin/tracker-mcp", "command"},
		{"command: [tracker-mcp", "command: [/opt/../tracker-mcp", "command"},
		{"command: [tracker-mcp", "command: [~other/tracker-mcp", "command"},
		{"command: [tracker-mcp", "command: [..", "command"},
		{"command: [tracker-mcp", `command: [""`, "command"},
		{`command: [tracker-mcp, --read-only, "a, b"]`, "command: []", "command"},
		{`command: [tracker-mcp, --read-only, "a, b"]`, "command: tracker-mcp", "command"},
		{`command: [tracker-mcp, --read-only, "a, b"]` + "\n", "", "command"},
		{"--read-only", `"--key=${TRACKER_KEY}"`, "${"},
		{"--read-only", "--a\tb", "control"},
		{"--read-only", "--a\u202eb", "control"},
		{"command:", "# ${HOME}\ncommand:", "${"},
		{"tools: [get_issue, get-comments]", "tools: []", "tools"},
		{"tools: [get_issue, get-comments]", `tools: ["*"]`, "tools"},
		{"tools: [get_issue, get-comments]", "tools: [get.issue]", "tools"},
		{"tools: [get_issue, get-comments]", "tools: [" + strings.Repeat("a, ", 21) + "]", "tools"},
		{"tools: [get_issue, get-comments]", "tools: [" + strings.Repeat("a", 65) + "]", "tools"},
		{"tracker.example.com", "*.example.com", "hosts"},
		{"tracker.example.com", "https://tracker.example.com", "hosts"},
		{"tracker.example.com", "tracker.example.com:443", "hosts"},
		{"tracker.example.com", "Tracker.example.com", "hosts"},
		{"tracker.example.com", "localhost", "hosts"},
		{"tracker.example.com", "10.0.0.1", "hosts"},
		{"[~/.config/tracker-mcp]", "[~]", "reads"},
		{"[~/.config/tracker-mcp]", "[.config/x]", "reads"},
		{"[~/.config/tracker-mcp]", "[~/.config/../.claude]", "reads"},
		{"[~/.config/tracker-mcp]", "[~/.config/]", "reads"},
		{"[~/.config/tracker-mcp]", "~/.config", "reads"},
		{"reads:", "env: [A]\nreads:", "env"},
		{"reads:", "tools: [other]\nreads:", "tools"},
		{"Read the issue with get_issue.", "", "instruction"},
		{"---\ncommand", "command", "front matter"},
		{"Read the issue", "The key is sk-ant-" + strings.Repeat("a1", 20) + ". Read the issue", "Anthropic key"},
	} {
		file := strings.Replace(good, c.old, c.new, 1)
		if file == good {
			t.Fatalf("%q is not in the file", c.old)
		}
		_, err := Parse([]byte(file))
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%q: %v, want %q", c.new, err, c.says)
		}
		if err != nil && strings.Contains(err.Error(), "a1a1") {
			t.Errorf("the key is in the error: %v", err)
		}
	}
}

func TestTheDigestIsOfWhatAPersonAllows(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	was := c.Digest()
	if len(was) != 64 {
		t.Fatalf("%q", was)
	}
	other := c
	other.Instruction = "Something else."
	if other.Digest() != was {
		t.Error("the instruction changes what is allowed")
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Command = []string{"tracker-mcp", "--read-only", "a, b", ""} },
		func(c *Config) { c.Command = []string{"tracker-mcp", "--read-onlya, b"} },
		// The same words, one moved from a list to the next.
		func(c *Config) { c.Command, c.Tools = c.Command[:2], append([]string{"a, b"}, c.Tools...) },
		func(c *Config) { c.Tools = c.Tools[:1] },
		func(c *Config) { c.Hosts = nil },
		func(c *Config) { c.Reads, c.Hosts = nil, append(c.Hosts, c.Reads...) },
	} {
		other := c
		change(&other)
		if other.Digest() == was {
			t.Errorf("%+v has the same digest", other)
		}
	}
}

func TestThePlacesAServerMayNotRead(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	data := filepath.Join(home, "Library", "Application Support", "Reel")
	project := filepath.Join(home, "work", "app")
	for _, dir := range []string{
		".config/tracker", ".config/other", ".claude/plugins", ".claude-work", "Library/Keychains", "Library/Application Support/Reel/state",
		"Library/Application Support/Reel2", "work/app/sub", "work/jig/.ai", "work/jig/deep/er", "work/jig2",
	} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{
		".config/to-claude": filepath.Join(home, ".claude"), ".config/to-home": home, ".claude-linked": outside,
		".config/to-jig": filepath.Join(home, "work", "jig", "deep"), "work/jig/out": outside,
		".claude.json": filepath.Join(home, ".config", "other"),
	} {
		if err := os.Symlink(to, filepath.Join(home, from)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "tracker", "login"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	places := func(reads ...string) ([]string, error) {
		return Config{Command: []string{"server"}, Reads: reads}.Places(home, data, "/usr/bin/true", []string{project})
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	got, err := places("~/.config/tracker", filepath.Join(home, "Library", "Application Support", "Reel2"), "~/work/jig2")
	want := []string{filepath.Join(real, ".config/tracker"), filepath.Join(real, "Library/Application Support/Reel2"), filepath.Join(real, "work/jig2")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%v %v", got, err)
	}
	if _, err := places("~/.config/tracker/login"); err != nil {
		t.Errorf("a file: %v", err)
	}
	for _, reads := range []string{
		home, "~/.config/to-home", root, "/",
		"~/Library", "~/Library/Application Support/Reel", "~/Library/Application Support/Reel/state", "~/library/application support/REEL",
		"~/.claude", "~/.claude/plugins", "~/.Claude", "~/.claude-work", "~/.config/to-claude", outside, "~/.config/other",
		"~/Library/Keychains",
		"~/work", "~/work/app", "~/work/app/sub", "~/WORK/APP",
		"~/work/jig", "~/work/jig/deep/er", "~/.config/to-jig", "~/work/jig/out", "~/work/jig/.ai",
		"~/.config/absent",
	} {
		_, err := places(reads)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), reads) {
			t.Errorf("%s: %v", reads, err)
		}
	}

	// The program is what an agent of a project could change.
	program := func(name, server string) error {
		_, err := Config{Command: []string{name}}.Places(home, data, server, []string{project})
		return err
	}
	if err := program("~/.config/tracker/serve", filepath.Join(real, ".config/tracker/serve")); err != nil {
		t.Errorf("a program of its own: %v", err)
	}
	for name, server := range map[string]string{
		"~/work/app/serve": filepath.Join(real, "work/app/serve"), "tracker": filepath.Join(real, "work/app/serve"),
		"~/work/jig/deep/serve": filepath.Join(real, "work/jig/deep/serve"),
		// A link in the project may be turned to another program.
		filepath.Join(project, "link"): "/usr/bin/true",
	} {
		if err := program(name, server); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
