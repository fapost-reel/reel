package tools_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const adapters = "github.com/fapost-reel/reel/adapters/"

// foreign are the imports of src that are an adapter of another port than delivery.
func foreign(path string, src []byte) (out []string, err error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	for _, spec := range f.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(imported, adapters) && !strings.HasPrefix(imported, adapters+"delivery/") {
			out = append(out, imported)
		}
	}
	return out, nil
}

func TestForeignFindsPlantedImports(t *testing.T) {
	src := "package p\n\nimport (\n\t\"fmt\"\n\t\"" + adapters + "delivery/acts\"\n\tg \"" + adapters + "project/git\"\n)\n"
	got, err := foreign("planted.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{adapters + "project/git"}; !slices.Equal(got, want) {
		t.Errorf("foreign = %q, want %q", got, want)
	}
}

// The ways into the daemon depend on domain and each other; cmd/reel gives them what another adapter
// does (ARCHITECTURE, "Boundaries and dependency direction").
func TestNoAdapterOfAnotherPortIsImported(t *testing.T) {
	// The tools with their MCP server, the actions they share with the page, and the socket.
	for _, root := range []string{".", "../acts", "../daemon"} {
		scanned := 0
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			bad, err := foreign(path, src)
			for _, imported := range bad {
				t.Errorf("%s imports %s", filepath.ToSlash(path), imported)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if scanned == 0 {
			t.Errorf("no file of %s was scanned", root)
		}
	}
}
