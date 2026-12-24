package git

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/settings"
)

// The profiles are the commit's: an edit in the checkout and a link in their place say nothing.
func TestTheProfilesCarryComesFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := newRepo(t, map[string]string{
		".ai/profiles/php/profile.yaml":     "carry: [vendor]\nlock: [composer.lock]\ninstall: composer install\n",
		".ai/profiles/laravel/profile.yaml": "extends: php\ncarry: [.env]\n",
		"outside/profile.yaml":              "carry: [from-a-link]\n",
	})
	if err := os.MkdirAll(filepath.Join(r.root, ".ai", "profiles", "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../outside/profile.yaml", filepath.Join(r.root, ".ai", "profiles", "linked", "profile.yaml")); err != nil {
		t.Fatal(err)
	}
	commit := r.commit()
	r.write(".ai/profiles/php/profile.yaml", "carry: [from-the-checkout]\n")
	got, err := Source{}.Derived(ctx, r.root, commit, []string{"generic", "laravel", "linked", "node"})
	want := settings.Derived{
		Carry: []settings.DerivedPath{{Path: ".env"}, {Path: "vendor", Install: "composer install"}},
		Locks: []string{"composer.lock"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, link := range []string{".ai", ".ai/profiles"} {
		r, _ := newRepo(t, map[string]string{"real/profiles/php/profile.yaml": "carry: [vendor]\n", "real/php/profile.yaml": "carry: [vendor]\n"})
		path := filepath.Join(r.root, link)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		to := map[string]string{".ai": "real", ".ai/profiles": "../real"}[link]
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
		got, err := Source{}.Derived(ctx, r.root, r.commit(), []string{"php"})
		if err != nil || got.Carry != nil {
			t.Errorf("%s is a link: %+v, %v", link, got, err)
		}
	}
	if _, err := (Source{}).Derived(ctx, r.root, "main", nil); err == nil {
		t.Error("a branch name was read")
	}
}
