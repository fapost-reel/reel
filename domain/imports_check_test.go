package domain

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

// forbidden returns the imports of a Go source file that the domain may not have: everything but
// the standard library and the module's own domain packages. The standard library is told apart
// by its paths having no dot in the first element; "C" is cgo, not a library.
func forbidden(module, filename string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var bad []string
	for _, spec := range f.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		first, _, _ := strings.Cut(path, "/")
		own := path == module || strings.HasPrefix(path, module+"/")
		standard := !own && !strings.Contains(first, ".") && path != "C"
		if !standard && !strings.HasPrefix(path, module+"/domain/") {
			bad = append(bad, path)
		}
	}
	return bad, nil
}
