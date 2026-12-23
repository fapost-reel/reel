package knowledge

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// atLine is the line and column that follow a path, as in "a.go:12:3" and "a.go#L12".
	atLine = regexp.MustCompile(`(:\d+(-\d+)?){1,2}$|#L?\d+(-L?\d+)?$`)
	// fileName is a name with an extension, which tells a new file from two words and a slash.
	fileName = regexp.MustCompile(`.\.[A-Za-z][A-Za-z0-9]*$`)
)

// Named are the repository paths a text names: those of the tree, and new files in folders of it.
func Named(tree map[string]File, text string) []string {
	folders := map[string]bool{}
	for p := range tree {
		for dir := path.Dir(p); dir != "." && !folders[dir]; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	found := map[string]bool{}
	// A link of Markdown gives its target as a word of its own.
	text = strings.ReplaceAll(text, "](", " ")
	words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n\"'`<>|,;=", r) })
	for _, word := range words {
		// Punctuation is taken off one mark at a time, so that a name that has some is found.
		for word != "" {
			word = atLine.ReplaceAllString(strings.TrimPrefix(word, "./"), "")
			if _, ok := tree[word]; ok {
				found[word] = true
				break
			}
			if last := len(word) - 1; last >= 0 && strings.IndexByte(".:!?*_)]}", word[last]) >= 0 {
				word = word[:last]
				continue
			}
			if word != "" && strings.IndexByte("([{*_", word[0]) >= 0 {
				word = word[1:]
				continue
			}
			if folders[path.Dir(word)] && path.Clean(word) == word && fileName.MatchString(path.Base(word)) && !folders[word] {
				found[word] = true
			}
			break
		}
	}
	return slices.Sorted(maps.Keys(found))
}
