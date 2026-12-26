package claudecode

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
)

var images = map[string]string{
	".png":  "\x89PNG\r\n\x1a\n rest",
	".jpg":  "\xff\xd8\xff\xe0 rest",
	".gif":  "GIF89a rest",
	".webp": "RIFF\x10\x00\x00\x00WEBPVP8 rest",
}

// held are the files of the state's temporary folder.
func (k *talking) held() []string {
	k.Helper()
	entries, err := os.ReadDir(filepath.Join(k.state, "tmp"))
	if err != nil {
		k.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A pasted image lands in the state of the conversation, by the type its bytes say, and is gone with
// it.
func TestAPastedImageLandsInTheState(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	seen := map[string]bool{}
	for ext, content := range images {
		path, err := c.Paste([]byte(content))
		if err != nil {
			t.Fatalf("%s: %v", ext, err)
		}
		if filepath.Dir(path) != filepath.Join(k.state, "tmp") || filepath.Ext(path) != ext || seen[path] {
			t.Errorf("%s was put at %s", ext, path)
		}
		seen[path] = true
		got, err := os.ReadFile(path)
		if info, stat := os.Stat(path); err != nil || stat != nil || string(got) != content || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v %q", ext, err, stat, got)
		}
	}
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	for path := range seen {
		if !gone(path) {
			t.Errorf("%s outlived the conversation", path)
		}
	}
}

// What is no image, is too large or comes after the end is refused, and nothing is written.
func TestAPasteThatIsRefused(t *testing.T) {
	k := newTalking(t)
	c := k.start()
	before := k.held()
	large := append([]byte(images[".png"]), bytes.Repeat([]byte{'a'}, executors.PasteLimit)...)
	for name, content := range map[string][]byte{
		"text": []byte("hello"), "svg": []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "pdf": []byte("%PDF-1.7"),
		"empty": nil, "riff that is no webp": []byte("RIFF\x10\x00\x00\x00WAVEfmt "), "too large": large,
	} {
		if path, err := c.Paste(content); err == nil || path != "" {
			t.Errorf("%s was taken: %q %v", name, path, err)
		}
	}
	if after := k.held(); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("the state holds %v", after)
	}
	// A link the agent laid where the next image would go is not written through.
	outside := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(outside, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"paste-1.png", "paste-2.png"} {
		if err := os.Symlink(outside, filepath.Join(k.state, "tmp", name)); err != nil {
			t.Fatal(err)
		}
	}
	path, err := c.Paste([]byte(images[".png"]))
	if got, _ := os.ReadFile(outside); string(got) != "mine" {
		t.Errorf("written through a link: %q", got)
	}
	if err != nil || filepath.Base(path) != "paste-3.png" {
		t.Errorf("beside the links: %q %v", path, err)
	}
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if path, err := c.Paste([]byte(images[".png"])); err == nil || path != "" {
		t.Errorf("after the end: %q %v", path, err)
	}
}
