package git

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	yaml "go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/domain/process"
)

// decode reads a process file, Reel's own and a project's alike. It refuses an unknown or
// repeated field, an empty file, a second document and a null.
func decode(name string, content []byte) (file process.File, err error) {
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("%w: %s: cannot be read: %v", process.ErrInvalid, name, fault)
		}
	}()
	// The library reads a null as an absent field, so "stages:" with nothing under it would
	// quietly say nothing.
	var tree any
	if err := yaml.Load(content, &tree); err != nil {
		return file, fmt.Errorf("%w: %s: %w", process.ErrInvalid, name, err)
	}
	if at, found := null(tree, ""); found {
		if at == "" {
			at = "the document"
		}
		return file, fmt.Errorf("%w: %s: %s is null; leave the field out instead", process.ErrInvalid, name, at)
	}
	if err := yaml.Load(content, &file, yaml.WithKnownFields()); err != nil {
		return file, fmt.Errorf("%w: %s: %w", process.ErrInvalid, name, err)
	}
	return file, nil
}

// null finds the first null of a decoded document and says where it is.
func null(v any, at string) (string, bool) {
	under := func(key string) string {
		if at == "" {
			return key
		}
		return at + "." + key
	}
	switch v := v.(type) {
	case nil:
		return at, true
	case []any:
		for i, x := range v {
			if found, ok := null(x, under(strconv.Itoa(i))); ok {
				return found, true
			}
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if found, ok := null(v[key], under(key)); ok {
				return found, true
			}
		}
	case map[any]any:
		for key, x := range v {
			if found, ok := null(x, under(fmt.Sprint(key))); ok {
				return found, true
			}
		}
	}
	return "", false
}
