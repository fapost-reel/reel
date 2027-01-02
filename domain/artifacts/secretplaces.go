package artifacts

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// HoldsSecret stands in every refusal of a content that holds a key, before the kinds and places.
const HoldsSecret = "holds a secret"

// placesNamed of one kind are named, the others are counted.
const placesNamed = 3

const aFilesName = "the name of a file"

// NameSecrets says which kinds of keys a content holds and where each stands, as
// "Anthropic key in a.go line 3, line 2 of the report", and never a key. It is "" when FindSecrets
// finds nothing, which alone decides.
func NameSecrets(content []byte) string { return NameSecretsIn("", content) }

// NameSecretsIn is NameSecrets for the content of the file of that name.
func NameSecretsIn(file string, content []byte) string {
	kinds := FindSecrets(content)
	if len(kinds) == 0 {
		return ""
	}
	places := map[string][]string{}
	seen := map[found]bool{}
	add := func(kind, place string) {
		if one := (found{kind, place}); !seen[one] {
			seen[one] = true
			places[kind] = append(places[kind], place)
		}
	}
	switch change, err := ParseChange(content); {
	case file != "":
		lineSecrets(content, shownName(file)+" line ", "", add)
	case err == nil:
		patchSecrets([]byte(change.Patch), add)
		lineSecrets([]byte(change.Summary), "line ", " of the report", add)
	case bytes.HasPrefix(content, []byte("diff --git ")):
		patchSecrets(content, add)
	default:
		lineSecrets(content, "line ", "", add)
	}
	named := make([]string, len(kinds))
	for i, kind := range kinds {
		named[i] = kind
		at := places[kind]
		if more := len(at) - placesNamed; more > 0 {
			word := "places"
			if more == 1 {
				word = "place"
			}
			named[i] += fmt.Sprintf(" in %s and %d more %s", strings.Join(at[:placesNamed], ", "), more, word)
		} else if len(at) > 0 {
			named[i] += " in " + strings.Join(at, ", ")
		}
	}
	// A name of a file is the agent's to choose: nothing is said of the places if one reads as a key.
	if text := strings.Join(named, "; "); len(FindSecrets([]byte(text))) == 0 {
		return text
	}
	return strings.Join(kinds, "; ")
}

// shownName is the name of a file as it may be repeated: without a key and on one line.
func shownName(name string) string {
	return oneLine(string(Redact([]byte(name))))
}

// found is a kind of key and where one stands.
type found struct{ kind, place string }

// keyAt is a kind of key and the bytes one begins and ends at.
type keyAt struct {
	kind    string
	at, end int
}

// keysAt are the keys of a content in the order they stand. A key is masked byte for byte with a
// character no shape takes, so what is found after it stands where it did.
func keysAt(content []byte) (keys []keyAt) {
	redact(content, func(kind string, from, to int) []byte {
		keys = append(keys, keyAt{kind, from, to})
		return bytes.Repeat([]byte("]"), to-from)
	})
	slices.SortFunc(keys, func(a, b keyAt) int { return cmp.Compare(a.at, b.at) })
	return keys
}

// AddedSecrets names the kinds of keys of next that stand, whole or in part, in a line old has not. The
// whole of next is searched: a private key is known by its header, which may have stood there before.
func AddedSecrets(old, next []byte) (kinds []string) {
	had := strings.Split(string(old), "\n")
	for _, k := range keysAt(next) {
		from, to := bytes.LastIndexByte(next[:k.at], '\n')+1, len(next)
		if i := bytes.IndexByte(next[k.end:], '\n'); i >= 0 {
			to = k.end + i
		}
		added := slices.ContainsFunc(strings.Split(string(next[from:to]), "\n"), func(line string) bool { return !slices.Contains(had, line) })
		if added && !slices.Contains(kinds, k.kind) {
			kinds = append(kinds, k.kind)
		}
	}
	return kinds
}

// lineSecrets gives each key the number of its line, between before and after. A file's name may
// be in them, so they are no format.
func lineSecrets(content []byte, before, after string, add func(kind, place string)) {
	line, done := 1, 0
	for _, k := range keysAt(content) {
		line += bytes.Count(content[done:k.at], []byte("\n"))
		done = k.at
		add(k.kind, before+strconv.Itoa(line)+after)
	}
}

// patchSecrets gives each key of a patch of git its file and line: of the file as the change left
// it, or as it was for a removed line. The lines of a hunk are counted as its header says, so a
// removed line that reads "--- x" is no header.
func patchSecrets(patch []byte, add func(kind, place string)) {
	keys := keysAt(patch)
	var name string
	// before and after are the lines of the hunk that are left, was and is their next numbers.
	before, after, was, is := 0, 0, 0, 0
	at := 0
	for line := range strings.SplitAfterSeq(string(patch), "\n") {
		end := at + len(line)
		line = strings.TrimSuffix(line, "\n")
		place := ""
		switch {
		case before > 0 || after > 0:
			switch {
			case strings.HasPrefix(line, "-"):
				place = "removed line " + strconv.Itoa(was)
				before, was = before-1, was+1
			case strings.HasPrefix(line, "+"):
				place = "line " + strconv.Itoa(is)
				after, is = after-1, is+1
			case strings.HasPrefix(line, `\`):
			default:
				place = "line " + strconv.Itoa(is)
				before, was, after, is = before-1, was+1, after-1, is+1
			}
		case strings.HasPrefix(line, "@@ "):
			was, before, is, after = hunkBounds(line)
		default:
			if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
				name, place = headerName(rest), aFilesName
			}
			for _, head := range []string{"--- ", "+++ ", "rename from ", "rename to ", "copy from ", "copy to "} {
				rest, ok := strings.CutPrefix(line, head)
				if !ok {
					continue
				}
				place = aFilesName
				// git ends a name that holds a space with a tab.
				rest = unquotePath(strings.TrimSuffix(rest, "\t"))
				switch {
				case rest == "/dev/null":
				case head == "+++ ":
					name = strings.TrimPrefix(rest, "b/")
				case head == "--- " && name == "":
					name = strings.TrimPrefix(rest, "a/")
				case head == "rename to " || head == "copy to ":
					name = rest
				}
			}
		}
		for len(keys) > 0 && keys[0].at < end {
			switch {
			case place == aFilesName:
				add(keys[0].kind, place)
			case place == "":
				add(keys[0].kind, shownName(name))
			default:
				add(keys[0].kind, shownName(name)+" "+place)
			}
			keys = keys[1:]
		}
		at = end
	}
}

// hunkBounds reads "@@ -was[,before] +is[,after] @@".
func hunkBounds(line string) (was, before, is, after int) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return 0, 0, 0, 0
	}
	bounds := func(field string) (from, count int) {
		start, many, given := strings.Cut(field[1:], ",")
		from, _ = strconv.Atoi(start)
		if count = 1; given {
			count, _ = strconv.Atoi(many)
		}
		return from, count
	}
	was, before = bounds(fields[1])
	is, after = bounds(fields[2])
	return was, before, is, after
}
