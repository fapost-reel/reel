package git

import (
	"context"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// What a project asks for is what the commit says, whatever lies in the folder since.
func TestTheProgramsOfACommitAreRead(t *testing.T) {
	r, _ := newRepo(t, map[string]string{
		"package.json": `{"engines": {"node": ">=22"}}`, ".node-version": "24\n", "bun.lock.md": "",
		".ai/profiles/shop/profile.yaml": "name: shop\nextends: node\n", ".ai/profiles/node/profile.yaml": "name: node\n",
	})
	commit := r.commit()
	r.write("package.json", `{"engines": {"node": ">=99"}}`)
	r.write(".nvmrc", "99")
	got, err := Source{}.Programs(context.Background(), r.root, commit, []string{"shop"})
	if err != nil || len(got) != 2 || got[0].Wants != ">=22" || got[1].Where != ".node-version" || !got[0].Needed {
		t.Fatalf("%+v %v", got, err)
	}
	if line, held := verify.Unmet(got, "v24.1.0", true); line != "" || held {
		t.Errorf("%q %v", line, held)
	}

	// Bun is told by its lock, and a commit with none of the files asks for nothing.
	r.write("bun.lock", "")
	if got, err := (Source{}).Programs(context.Background(), r.root, r.commit(), []string{"node"}); err != nil || len(got) == 0 || got[0].Needed {
		t.Errorf("with Bun: %+v %v", got, err)
	}
	empty, first := newRepo(t, map[string]string{"web/package.json": `{"engines": {"node": ">=22"}}`})
	if got, err := (Source{}).Programs(context.Background(), empty.root, first, []string{"node"}); err != nil || len(got) != 0 {
		t.Errorf("nothing asked: %+v %v", got, err)
	}
	if _, err := (Source{}).Programs(context.Background(), empty.root, "main", nil); err == nil {
		t.Error("a name of a branch was taken")
	}
}
