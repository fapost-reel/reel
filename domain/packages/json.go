package packages

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// object reads a JSON object in the one way every program reads it. Go takes "Resolved" for "resolved" when it
// fills a struct, and programs differ on a key that is there twice: keys stay as written, a second one is refused.
func object(b []byte) (map[string]any, error) {
	if len(b) > maxBytes || !utf8.Valid(b) {
		return nil, fmt.Errorf("%w: too large or not UTF-8", ErrUnreadable)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := value(d, 0)
	out, ok := v.(map[string]any)
	if _, end := d.Token(); err == nil && (!ok || end != io.EOF) {
		err = errors.New("not one JSON object")
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	return out, nil
}

func value(d *json.Decoder, depth int) (any, error) {
	t, err := d.Token()
	if err != nil || depth > maxDepth {
		return nil, errors.New("not JSON, or nested too deep")
	}
	if text, is := t.(string); is && strings.ContainsRune(text, utf8.RuneError) {
		// Half a surrogate pair becomes this character: two different texts would look the same.
		return nil, errors.New("text that is not Unicode")
	}
	open, is := t.(json.Delim)
	if !is {
		return t, nil
	}
	object, list := map[string]any{}, []any{}
	for d.More() {
		v, err := value(d, depth+1)
		if err != nil {
			return nil, err
		}
		if open == '[' {
			list = append(list, v)
			continue
		}
		key := v.(string)
		if _, twice := object[key]; twice || key == "__proto__" {
			return nil, fmt.Errorf("the key %s is there twice or not a plain one", shown(key))
		}
		if object[key], err = value(d, depth+1); err != nil {
			return nil, err
		}
	}
	if _, err := d.Token(); err != nil {
		return nil, errors.New("not JSON")
	}
	if open == '[' {
		return list, nil
	}
	return object, nil
}

// fields reads the fields of one object and remembers those of another kind than expected.
type fields struct {
	of    map[string]any
	wrong []string
}

func field[T any](f *fields, key string) T {
	v, there := f.of[key]
	out, ok := v.(T)
	if there && !ok {
		f.wrong = append(f.wrong, key)
	}
	return out
}

// names is an object of texts, such as the dependencies of a package.
func (f *fields) names(key string) map[string]string {
	out := map[string]string{}
	for name, v := range field[map[string]any](f, key) {
		text, ok := v.(string)
		if !ok {
			f.wrong = append(f.wrong, key)
		}
		out[name] = text
	}
	return out
}

// unknown are the keys outside a list or of another kind than it says, and the fields read so far that were.
// A kind is some of "s" text, "b" yes or no, "o" object, "l" list; no kind is any.
func (f *fields) unknown(known map[string]string) []string {
	out := slices.Clone(f.wrong)
	for key, v := range f.of {
		kind := "-"
		switch v.(type) {
		case string:
			kind = "s"
		case bool:
			kind = "b"
		case map[string]any:
			kind = "o"
		case []any:
			kind = "l"
		}
		if kinds, is := known[key]; !is || kinds != "" && !strings.Contains(kinds, kind) {
			out = append(out, shown(key))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// without is an object less some keys.
func without(of map[string]any, keys ...string) map[string]any {
	out := maps.Clone(of)
	maps.DeleteFunc(out, func(key string, _ any) bool { return slices.Contains(keys, key) })
	return out
}
