package verify_test

import (
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
)

// The cases of Jig's profiles-stack-readers for carry and lock.
func TestWhatTheStackAsksATreeToBeGiven(t *testing.T) {
	t.Parallel()
	tree := &project{files: map[string]string{
		".ai/profiles/php/profile.yaml":     "name: php\ncarry: [vendor]\nlock: [composer.lock]\ninstall: composer install\n",
		".ai/profiles/laravel/profile.yaml": "name: laravel\nextends: php\ncarry: [.env, vendor/]\ninstall: php artisan x\n",
		".ai/profiles/node/profile.yaml":    "name: node\ncarry: [node_modules, /abs]\nlock: [package-lock.json, composer.lock]\n",
		".ai/profiles/linked/profile.yaml":  "name: linked\ncarry: [from-a-link]\n",
		".ai/profiles/bad/profile.yaml":     "name: bad\nextends: php\nchecks.tests.nothing: x\ncarry: [bad-own]\n",
		".ai/profiles/round/profile.yaml":   "name: round\nextends: round\ncarry: [round-own]\n",
	}, links: []string{".ai/profiles/linked/profile.yaml"}}
	for name, c := range map[string]struct {
		profiles []string
		want     settings.Derived
	}{
		// The base of a layer is asked too, and the profile that named a path first says how it is installed.
		"a layer": {[]string{"generic", "laravel", "node"}, settings.Derived{
			Carry: []settings.DerivedPath{{Path: ".env", Install: "php artisan x"}, {Path: "vendor", Install: "php artisan x"},
				{Path: "node_modules"}, {Path: "/abs"}},
			Locks: []string{"composer.lock", "package-lock.json"},
		}},
		"a link and none": {[]string{"generic", "linked", "absent"}, settings.Derived{}},
		// A layer whose table is wrong keeps its list.
		"a bad table": {[]string{"bad"}, settings.Derived{
			Carry: []settings.DerivedPath{{Path: "bad-own"}, {Path: "vendor", Install: "composer install"}}, Locks: []string{"composer.lock"},
		}},
		// A stack that cannot be built leaves the profiles that were named.
		"no stack": {[]string{"round", "php"}, settings.Derived{
			Carry: []settings.DerivedPath{{Path: "round-own"}, {Path: "vendor", Install: "composer install"}}, Locks: []string{"composer.lock"},
		}},
	} {
		got, err := verify.Derived(c.profiles, tree)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
