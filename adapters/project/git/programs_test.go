package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// What a project asks for is what the commit says, whatever lies in the folder since.
func TestTheProgramsOfACommitAreRead(t *testing.T) {
	r, _ := newRepo(t, map[string]string{
		"package.json": `{"engines": {"node": ">=22"}, "scripts": {"test": "node t.js"}}`, ".node-version": "24\n", "bun.lock.md": "",
		".ai/profiles/shop/profile.yaml": "name: shop\nextends: node\n", ".ai/profiles/node/profile.yaml": "name: node\nchecks: [tests]\n",
	})
	commit := r.commit()
	r.write("package.json", `{"engines": {"node": ">=99"}}`)
	r.write(".nvmrc", "99")
	got, err := Source{}.Programs(context.Background(), r.root, commit, []string{"shop"})
	if err != nil || len(got) != 2 || got[0].Wants != ">=22" || got[1].Where != ".node-version" || !got[0].Needed {
		t.Fatalf("%+v %v", got, err)
	}
	if line, held := verify.Unmet(got, "v24.1.0", true, false); line != "" || held {
		t.Errorf("%q %v", line, held)
	}

	// Bun is told by its lock, and a commit with none of the files asks for nothing.
	r.write("bun.lock", "")
	if got, err := (Source{}).Programs(context.Background(), r.root, r.commit(), []string{"node"}); err != nil || len(got) == 0 || got[0].Needed {
		t.Errorf("with Bun: %+v %v", got, err)
	}

	// A link is followed nowhere, not even to a file of the same commit.
	for _, name := range verify.ProgramFiles {
		text := "22"
		switch name {
		case "package.json":
			text = `{"engines": {"node": ">=22"}}`
		case "composer.json":
			text = `{"require": {"php": ">=8.4"}}`
		case ".python-version":
			text = "3.12"
		}
		linked, _ := newRepo(t, map[string]string{"real": text})
		if err := os.Symlink("real", filepath.Join(linked.root, name)); err != nil {
			t.Fatal(err)
		}
		if got, err := (Source{}).Programs(context.Background(), linked.root, linked.commit(), []string{"node"}); err != nil || len(got) != 0 {
			t.Errorf("%s is a link: %+v %v", name, got, err)
		}
	}
	// PHP's and Python's files are read from the commit too.
	others, _ := newRepo(t, map[string]string{"composer.json": `{"require": {"php": "^8.4"}}`, ".python-version": "3.12\n"})
	if got, err := (Source{}).Programs(context.Background(), others.root, others.commit(), []string{"php"}); err != nil || len(got) != 2 || got[0].Program != "php" || got[1].Program != "python3" {
		t.Errorf("%+v %v", got, err)
	}
	empty, first := newRepo(t, map[string]string{"web/package.json": `{"engines": {"node": ">=22"}}`})
	if got, err := (Source{}).Programs(context.Background(), empty.root, first, []string{"node"}); err != nil || len(got) != 0 {
		t.Errorf("nothing asked: %+v %v", got, err)
	}
	if _, err := (Source{}).Programs(context.Background(), empty.root, "main", nil); err == nil {
		t.Error("a name of a branch was taken")
	}
}
