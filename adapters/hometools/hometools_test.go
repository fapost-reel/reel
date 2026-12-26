package hometools

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// home is a made-up home folder with one whole version of Node.
func home(t *testing.T) (dir, version string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	version = filepath.Join(dir, ".nvm/versions/node/v20.1.0")
	folders(t, version, "bin", "lib", "etc", "share")
	folders(t, dir, ".ssh")
	return dir, version
}

func folders(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := errors.Join(os.RemoveAll(at), os.Symlink(to, at)); err != nil {
		t.Fatal(err)
	}
}

var node = workspace.HomeTool{Manager: "nvm", Version: "v20.1.0"}

func TestOnlyTheFoldersOfOneVersionAreOpened(t *testing.T) {
	t.Parallel()
	dir, version := home(t)
	got, err := Home{Dir: dir}.Open(node)
	want := []string{filepath.Join(version, "bin"), filepath.Join(version, "lib"), filepath.Join(version, "share")}
	if err != nil || got.Bin != want[0] || !slices.Equal(got.Read, want) {
		t.Errorf("%+v %v, want %q", got, err, want)
	}
}

// Whatever would lead out of the version's own folder, or is no version found there, opens nothing.
func TestWhatIsNoFolderOfAVersionIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tool workspace.HomeTool
		make func(t *testing.T, dir, version string)
	}{
		"not there":           {tool: workspace.HomeTool{Manager: "nvm", Version: "v18.0.0"}},
		"another case":        {tool: workspace.HomeTool{Manager: "nvm", Version: "V20.1.0"}},
		"no known manager":    {tool: workspace.HomeTool{Manager: "ssh", Version: "v20.1.0"}},
		"the folder above":    {tool: workspace.HomeTool{Manager: "nvm", Version: ".."}},
		"the versions folder": {tool: workspace.HomeTool{Manager: "nvm", Version: "."}},
		"no version":          {tool: workspace.HomeTool{Manager: "nvm"}},
		"a path":              {tool: workspace.HomeTool{Manager: "nvm", Version: "v20.1.0/../../../../.ssh"}},
		"a link to the home":  {tool: node, make: func(t *testing.T, dir, version string) { link(t, dir, version) }},
		"a link to the keys":  {tool: node, make: func(t *testing.T, dir, version string) { link(t, filepath.Join(dir, ".ssh"), version) }},
		"a link beside": {tool: node, make: func(t *testing.T, dir, version string) {
			folders(t, filepath.Dir(version), "v21.0.0/bin")
			link(t, "v21.0.0", version)
		}},
		"a manager behind a link": {tool: node, make: func(t *testing.T, dir, version string) {
			if err := os.Rename(filepath.Join(dir, ".nvm"), filepath.Join(dir, "dotfiles")); err != nil {
				t.Fatal(err)
			}
			link(t, "dotfiles", filepath.Join(dir, ".nvm"))
		}},
		"programs behind a link": {tool: node, make: func(t *testing.T, dir, version string) {
			link(t, filepath.Join(dir, ".ssh"), filepath.Join(version, "bin"))
		}},
		"no programs": {tool: node, make: func(t *testing.T, dir, version string) {
			if err := os.Remove(filepath.Join(version, "bin")); err != nil {
				t.Fatal(err)
			}
		}},
		"a file": {tool: node, make: func(t *testing.T, dir, version string) {
			if err := errors.Join(os.RemoveAll(version), os.WriteFile(version, nil, 0o600)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, version := home(t)
			if c.make != nil {
				c.make(t, dir, version)
			}
			if got, err := (Home{Dir: dir}).Open(c.tool); !errors.Is(err, workspace.ErrNoHomeTool) || got.Bin != "" || got.Read != nil {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

// A folder beside bin that is a link is left out: the others are the version's own.
func TestALinkBesideTheProgramsIsLeftOut(t *testing.T) {
	t.Parallel()
	dir, version := home(t)
	link(t, filepath.Join(dir, ".ssh"), filepath.Join(version, "lib"))
	got, err := Home{Dir: dir}.Open(node)
	if err != nil || !slices.Equal(got.Read, []string{filepath.Join(version, "bin"), filepath.Join(version, "share")}) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestAHomeThatIsNoFolderOpensNothing(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"/", "relative", "/no/such/home"} {
		if got, err := (Home{Dir: dir}).Open(node); err == nil {
			t.Errorf("%s: %+v", dir, got)
		}
	}
}

// What a person may choose is what would open, the newest first.
func TestTheVersionsToChooseFrom(t *testing.T) {
	t.Parallel()
	dir, version := home(t)
	at := filepath.Dir(version)
	folders(t, at, "v9.9.9/bin", "v20.10.0/bin", "without-programs", "a b/bin")
	link(t, dir, filepath.Join(at, "v99.0.0"))
	h := Home{Dir: dir}
	if got, err := h.Versions("nvm"); err != nil || !slices.Equal(got, []string{"v20.10.0", "v20.1.0", "v9.9.9"}) {
		t.Errorf("%q %v", got, err)
	}
	if got, err := h.Versions("pyenv"); err != nil || got != nil {
		t.Errorf("a manager that is not there: %q %v", got, err)
	}
	link(t, dir, filepath.Join(dir, ".pyenv"))
	if got, err := h.Versions("pyenv"); err == nil {
		t.Errorf("a manager behind a link: %q", got)
	}
	if got, err := h.Versions("ssh"); err == nil {
		t.Errorf("no known manager: %q", got)
	}
}

// herd is a made-up home of Laravel Herd: two versions of PHP, each one file, beside the programs Herd
// keeps with them, its link to the current one and names that are no version of a PHP.
func herd(t *testing.T) (dir, bin string) {
	t.Helper()
	dir, _ = home(t)
	bin = filepath.Join(dir, "Library/Application Support/Herd/bin")
	folders(t, bin, "php80")
	for _, name := range []string{"php83", "php84", "composer", "expose", "php84-fpm", "php8", "php8400"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "php81"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link(t, "php84", filepath.Join(bin, "php"))
	link(t, "php84", filepath.Join(bin, "php85"))
	link(t, filepath.Join(dir, ".ssh"), filepath.Join(bin, "php74"))
	return dir, bin
}

// Of a PHP of Herd's the one file is opened and nothing beside it, and only a plain program under the
// name of a version is one.
func TestOnlyTheFileOfOnePHPOfHerdsIsOpened(t *testing.T) {
	t.Parallel()
	dir, bin := herd(t)
	h := Home{Dir: dir}
	if got, err := h.Versions("herd"); err != nil || !slices.Equal(got, []string{"php84", "php83"}) {
		t.Errorf("to choose from: %q %v", got, err)
	}
	at := filepath.Join(bin, "php84")
	got, err := h.Open(workspace.HomeTool{Manager: "herd", Version: "php84"})
	if err != nil || got.Program != at || got.Command != "php" || got.Bin != "" || !slices.Equal(got.Read, []string{at}) {
		t.Errorf("%+v %v", got, err)
	}
	for _, name := range []string{"composer", "expose", "php", "php84-fpm", "php8", "php8400", "PHP84", "php85", "php74", "php81", "php80", "php82",
		"../bin/php84", ""} {
		got, err := h.Open(workspace.HomeTool{Manager: "herd", Version: name})
		if !errors.Is(err, workspace.ErrNoHomeTool) || got.Program != "" || got.Read != nil {
			t.Errorf("%q: %+v %v", name, got, err)
		}
	}
	// A link on the way to the versions is followed no more than one of them.
	for _, folder := range []string{"Library/Application Support/Herd/bin", "Library/Application Support/Herd", "Library"} {
		dir, _ := herd(t)
		moved := filepath.Join(dir, "moved")
		if err := os.Rename(filepath.Join(dir, folder), moved); err != nil {
			t.Fatal(err)
		}
		link(t, moved, filepath.Join(dir, folder))
		h := Home{Dir: dir}
		if got, err := h.Open(workspace.HomeTool{Manager: "herd", Version: "php84"}); err == nil {
			t.Errorf("%s is a link: %+v", folder, got)
		}
		if got, err := h.Versions("herd"); err == nil {
			t.Errorf("%s is a link: %q", folder, got)
		}
	}
	// A Mac without Herd has none, which is no problem.
	without, _ := home(t)
	if got, err := (Home{Dir: without}).Versions("herd"); err != nil || got != nil {
		t.Errorf("no Herd: %q %v", got, err)
	}
}
