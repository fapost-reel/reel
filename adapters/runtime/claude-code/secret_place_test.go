package claudecode

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// The adapter refuses a key before anything leaves it, and says where the key stands.
func TestARefusedSecretIsNamedWithItsPlace(t *testing.T) {
	t.Parallel()
	secret := fakeToken()
	outside := func(files map[string]string) func(tree, state string) {
		return func(tree, state string) {
			for name, content := range files {
				write(t, filepath.Join(tree, name), content)
			}
			write(t, filepath.Join(state, "out", "change.md"), "Changed.\n")
		}
	}
	for name, c := range map[string]struct {
		kind artifacts.Kind
		act  func(tree, state string)
		want string
	}{
		"a text":        {artifacts.Specification, outputs(t, map[string]string{"specification.md": "# Spec\n" + secret + "\n"}), "the artifact holds a secret: Anthropic key in line 2"},
		"a change":      {artifacts.Change, outside(map[string]string{"a_test.go": "package a\n" + secret + "\n"}), "the artifact holds a secret: Anthropic key in a_test.go line 2"},
		"a binary file": {artifacts.Change, outside(map[string]string{"blob.bin": "\x00\x01\n" + secret + "\n"}), "the change holds a secret: Anthropic key in blob.bin line 2"},
	} {
		f := newRun(t, recording(t, "success"), c.kind)
		f.sandbox.act = c.act
		res := result(t, f.start(t))
		message := res.Failure.Message
		if strings.Contains(message, secret) {
			t.Fatalf("%s: the key is repeated", name)
		}
		if res.Status != executors.Failed || res.Failure.Kind != executors.Validation || message != c.want {
			t.Errorf("%s: %s %q %q", name, res.Status, res.Failure.Kind, message)
		}
	}
}

// What a conversation may not be given is named the same way.
func TestAConversationRefusesASecretWithItsPlace(t *testing.T) {
	t.Parallel()
	secret := fakeToken()
	for want, talk := range map[string]executors.Talk{
		"10-a.md holds a secret: Anthropic key in line 2": {Files: []executors.File{{Name: "10-a.md", Content: []byte("x\n" + secret)}}},
		"the change holds a secret: Anthropic key in a.go line 1": {
			Patch: []byte("diff --git a/a.go b/a.go\n@@ -0,0 +1 @@\n+" + secret + "\n")},
	} {
		err := admit(talk)
		if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q", want)
		}
	}
}
