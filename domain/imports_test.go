// Package domain holds Reel's domain packages. They import the standard library and each other,
// never a framework or an adapter (adr-20261221-the-core-is-go-with-laravel-for-go-at-the-edges).
package domain

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func modulePath(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "module" {
			return f[1]
		}
	}
	t.Fatal("go.mod names no module")
	return ""
}

func TestForbiddenFindsPlantedImports(t *testing.T) {
	const module = "example.com/m"
	src := `package p

import (
	"C"
	"encoding/json"
	"strings"

	"example.com/m"
	"example.com/m/adapters/store/sqlite"
	alias "example.com/m/domain/jigformat"
	"example.com/m/internal/buildinfo"
	_ "github.com/some/framework"
	"golang.org/x/text"
	"example.com/other/domain/x"
)
`
	got, err := forbidden(module, "planted.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"C", "example.com/m", "example.com/m/adapters/store/sqlite", "example.com/m/internal/buildinfo",
		"github.com/some/framework", "golang.org/x/text", "example.com/other/domain/x"}
	if !slices.Equal(got, want) {
		t.Errorf("forbidden = %q, want %q", got, want)
	}
}

func TestDomainImports(t *testing.T) {
	module, packaged := modulePath(t), 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		bad, err := forbidden(module, path, src)
		if err != nil {
			return err
		}
		for _, imported := range bad {
			t.Errorf("domain/%s imports %s", filepath.ToSlash(path), imported)
		}
		if filepath.Dir(path) != "." {
			packaged++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if packaged == 0 {
		t.Fatal("no file of a domain package was scanned")
	}
}
