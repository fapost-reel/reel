package seatbelt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

func TestSealed(t *testing.T) {
	t.Parallel()
	const own, was = ".claude/settings.local.json", "of-the-person\n"
	nested := "sub/" + own
	// present is a tree with the person's file; absent is one without its folder.
	present := func(t *testing.T) *fixture {
		f := newFixture(t)
		write(t, filepath.Join(f.tree, own), was)
		return f
	}
	absent := newFixture
	sealed := func(f *fixture) workspace.Limits {
		l := f.limits()
		l.Sealed = []string{"settings.local.json", ".lefthook-local."}
		return l
	}
	content := func(f *fixture, name string) string {
		b, err := os.ReadFile(filepath.Join(f.tree, name))
		if err != nil {
			return "<absent>"
		}
		return string(b)
	}
	for name, c := range map[string]struct {
		in           func(t *testing.T) *fixture
		script, file string
	}{
		"write":         {present, `echo x > .claude/settings.local.json`, own},
		"append":        {present, `echo x >> .claude/settings.local.json`, own},
		"create":        {absent, `mkdir .claude && echo x > .claude/settings.local.json`, own},
		"other case":    {absent, `mkdir .claude && echo x > .claude/Settings.LOCAL.json`, own},
		"long s":        {absent, `mkdir .claude && echo x > .claude/ſettings.local.json`, own},
		"rename over":   {present, `echo x > new && mv -f new .claude/settings.local.json`, own},
		"hard link":     {present, `ln .claude/settings.local.json linked && echo x >> linked`, own},
		"symlink":       {present, `ln -s .claude/settings.local.json soft && echo x >> soft`, own},
		"link as it":    {absent, `mkdir .claude && echo x > x && ln -s ../x .claude/settings.local.json`, own},
		"moved folder":  {absent, `mkdir x && echo x > x/settings.local.json && mv x .claude`, own},
		"linked folder": {absent, `mkdir x && echo x > x/settings.local.json && ln -s x .claude`, own},
		"nested":        {absent, `mkdir -p sub x && echo x > x/settings.local.json && mv x sub/.claude`, nested},
		"extension":     {absent, `echo x > .Lefthook-local.yml`, ".lefthook-local.yml"},
		"removal":       {present, `rm -f .claude/settings.local.json`, own},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			control := c.in(t)
			before := content(control, c.file)
			if out, err := control.inside(control.limits(), c.script); err != nil || content(control, c.file) == before {
				t.Fatalf("control: %v %s", err, out)
			}
			f := c.in(t)
			if out, err := f.inside(sealed(f), c.script); err == nil {
				t.Errorf("not refused: %q", out)
			}
			if got := content(f, c.file); got != before {
				t.Errorf("the file is now %q, was %q", got, before)
			}
		})
	}
	t.Run("the rest stays usable", func(t *testing.T) {
		t.Parallel()
		f := present(t)
		out, err := f.inside(sealed(f), `cat .claude/settings.local.json && echo x > .claude/settings.json &&
			mkdir -p .claude/skills && echo x > .claude/skills/x && echo x > settings.json &&
			echo x > .claude/settings.local.json.example && echo x > .lefthook-local.yml.example`)
		if err != nil || out != was {
			t.Errorf("%v %q", err, out)
		}
	})
	// A package may bring such a file: an install takes it away, and can make none.
	t.Run("packages", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		const shipped = "node_modules/p/.claude/settings.local.json"
		write(t, filepath.Join(f.tree, shipped), was)
		write(t, filepath.Join(f.outside, shipped), was)
		l := sealed(f)
		for _, script := range []string{
			`echo x > ` + shipped, `mkdir -p vendor/q && echo x > vendor/q/settings.local.json`,
			`rm -f '` + f.outside + `/` + shipped + `'`,
		} {
			if out, err := f.inside(l, script); err == nil {
				t.Errorf("%s: not refused: %s", script, out)
			}
		}
		if out, err := f.inside(l, `rm -r node_modules/p`); err != nil {
			t.Errorf("%v %s", err, out)
		}
		// Neither .git nor a project that lies below a folder of that name is opened by it.
		const branch = ".git/refs/heads/vendor/settings.local.json"
		write(t, filepath.Join(f.tree, branch), was)
		if out, err := f.inside(l, `rm -f `+branch); err == nil || content(f, branch) != was {
			t.Errorf("a file of .git went: %s", out)
		}
		l.Tree = filepath.Join(f.tree, "vendor", "app")
		write(t, filepath.Join(l.Tree, "settings.local.json"), was)
		if out, err := f.inside(l, `rm -f vendor/app/settings.local.json settings.local.json`); err == nil ||
			content(f, "vendor/app/settings.local.json") != was {
			t.Errorf("a file of a project below vendor went: %s", out)
		}
	})
	t.Run("links", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		write(t, filepath.Join(f.tree, "sub", "real", "x"), was)
		if err := os.Symlink("real", filepath.Join(f.tree, "sub", "link")); err != nil {
			t.Fatal(err)
		}
		l := f.limits()
		l.Links = []string{"sub/link"}
		for _, script := range []string{
			`rm sub/link`, `mv sub/link sub/moved`, `ln -sfn elsewhere sub/link`, `mv sub moved`, `echo x > x && mv -f x sub/link`,
		} {
			if _, err := f.inside(l, script); err == nil && script != `echo x > x && mv -f x sub/link` {
				t.Errorf("%s: not refused", script)
			}
			if to, err := os.Readlink(filepath.Join(f.tree, "sub", "link")); err != nil || to != "real" {
				t.Fatalf("%s: the link is %q %v", script, to, err)
			}
		}
		if out, err := f.inside(l, `echo y > sub/link/x`); err != nil {
			t.Errorf("what it leads to: %v %s", err, out)
		}
		for _, bad := range []string{"../x", "/x", ".", "sub/link/x"} {
			l.Links = []string{bad}
			if _, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/true"}); err == nil {
				t.Errorf("%q: accepted", bad)
			}
		}
	})
	t.Run("unsafe names", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		for _, name := range []string{"", `a"b`, "a/b", "a b"} {
			l := f.limits()
			l.Sealed = []string{name}
			if _, err := f.box.Run(context.Background(), l, workspace.Command{Path: "/usr/bin/true"}); err == nil {
				t.Errorf("%q: accepted", name)
			}
		}
	})
}
