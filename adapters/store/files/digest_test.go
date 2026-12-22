package files

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetRefusesChangedContent(t *testing.T) {
	ctx, s := context.Background(), New(filepath.Join(t.TempDir(), "Application Support", "Reel"))
	digest, err := s.Put(ctx, []byte("# Spec\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, digest); err != nil || string(got) != "# Spec\n" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := os.WriteFile(s.path(digest), []byte("# Other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, digest); err == nil {
		t.Errorf("changed content was returned: %q", got)
	}
	// Writing the content again repairs the file.
	if _, err := s.Put(ctx, []byte("# Spec\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, digest); err != nil {
		t.Errorf("after a second Put: %v", err)
	}
	left, err := filepath.Glob(filepath.Join(filepath.Dir(s.path(digest)), ".new-*"))
	if err != nil || len(left) != 0 {
		t.Errorf("temporary files left: %v %v", left, err)
	}
}

func TestGetRefusesANameThatIsNoDigest(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(data)
	for _, name := range []string{"", "a", "../secret", "..", strings.Repeat("g", 64), strings.Repeat("A", 64)} {
		if got, err := s.Get(context.Background(), name); err == nil {
			t.Errorf("Get(%q) = %q", name, got)
		}
	}
}
