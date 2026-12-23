package jigformat

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

const nested = `git:
  flow: staging
`

// A file a newer Jig wrote in nested sections must not read as a file that sets nothing: a rule of
// the team would be passed over.
func TestANewerFormatIsNotEmpty(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"a nested section":     nested,
		"a section after keys": "forge: none\nhooks:\n  ready: [a.sh]\n",
		"a list in lines":      "worktree.carry:\n- node_modules\n",
		"an indented list":     "worktree.carry:\n  - node_modules\n",
		"a flow map":           "git: {flow: staging}\n",
		"a line of no key":     "git.flow staging\n",
	} {
		if _, err := ParseConfig([]byte(text)); !errors.Is(err, ErrNewerFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	this, err := os.ReadFile("../../.ai/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"nothing":              "",
		"this repository's":    string(this),
		"crlf":                 "# a\r\n\r\nforge: auto\r\n",
		"indented comments":    "  # git.flow: staging\n\t# more\nforge: auto\n",
		"a document marker":    "---\nforge: auto\n",
		"a byte order mark":    "\ufeff# a\nforge: auto\n",
		"a template of a name": "git.branch_template: {id}-work\n",
	} {
		if _, err := ParseConfig([]byte(text)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Jig's rule: the first line that begins "key:" wins, what follows "#" is a comment, and a key set
// to nothing is as one not set.
func TestAKeyIsReadAsJigReadsIt(t *testing.T) {
	t.Parallel()
	c, err := ParseConfig([]byte("# git.flow: staging\ngit.flow: direct   # or staging\ngit.flow: staging\n" +
		"worktree.carry: [a, \"b c\", ]\r\nforge:\nforge: none\nhooks.ship:x.sh\n"))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"git.flow": "direct", "forge": "", "hooks.ship": "x.sh", "worktree.share": ""} {
		if got := c.Value(key); got != want {
			t.Errorf("%s: %q, not %q", key, got, want)
		}
	}
	if got := InlineList(c.Value("worktree.carry")); !slices.Equal(got, []string{"a", "b c"}) {
		t.Errorf("carry %q", got)
	}
}

// An edit changes its own line: comments, unknown keys and line endings stay byte for byte.
func TestAChangeKeepsTheRestOfTheFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ before, key, value, after string }{
		"a value with a comment": {"# head\nx.unknown:  1\ngit.branch_template: task/{id}   # ids\nforge: auto\n",
			"git.branch_template", "t/{id}", "# head\nx.unknown:  1\ngit.branch_template: t/{id}   # ids\nforge: auto\n"},
		"crlf":            {"a: 1\r\nforge: auto\r\nb: 2", "forge", "none", "a: 1\r\nforge: none\r\nb: 2"},
		"only the first":  {"forge: auto\nforge: auto\n", "forge", "none", "forge: none\nforge: auto\n"},
		"an empty value":  {"forge:   # which\n", "forge", "none", "forge: none   # which\n"},
		"an absent key":   {"a: 1\r\n# forge: gitlab\r\n", "forge", "none", "a: 1\r\n# forge: gitlab\r\nforge: none\r\n"},
		"no last newline": {"a: 1", "forge", "none", "a: 1\nforge: none"},
		"from nothing":    {"", "worktree.carry", "[node_modules]", "worktree.carry: [node_modules]\n"},
	} {
		config, err := ParseConfig([]byte(c.before))
		if err == nil {
			err = config.Set(c.key, c.value)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := string(config.Bytes()); got != c.after {
			t.Errorf("%s: %q, not %q", name, got, c.after)
		}
	}
	// What would not read back as written is refused, and nothing changes. A dot of a key stands
	// for any character to Jig, so a line of another key is not rewritten under this one's name.
	const before = "git_flow: direct\n"
	for name, set := range map[string][2]string{
		"a comment sign": {"forge", "no#ne"}, "a line break": {"forge", "a\nb"}, "a blank end": {"forge", "none "},
		"nothing": {"forge", ""}, "no key": {"a b", "1"}, "another key's line": {"git.flow", "staging"},
	} {
		config, err := ParseConfig([]byte(before))
		if err != nil {
			t.Fatal(err)
		}
		if err := config.Set(set[0], set[1]); err == nil || string(config.Bytes()) != before {
			t.Errorf("%s: %v, %q", name, err, config.Bytes())
		}
	}
	for _, items := range [][]string{{"a,b"}, {"a#b"}, {`"a"`}, {" a"}, {""}, {"a]"}} {
		if got, err := ConfigList(items); err == nil {
			t.Errorf("%q written as %s", items, got)
		}
	}
	got, err := ConfigList([]string{"node_modules", "web/node modules"})
	if err != nil || !slices.Equal(InlineList(got), []string{"node_modules", "web/node modules"}) || !strings.HasPrefix(got, "[") {
		t.Errorf("%q: %v", got, err)
	}
}
