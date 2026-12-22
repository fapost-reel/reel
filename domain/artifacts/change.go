package artifacts

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ChangeContent is what a change artifact holds: enough to rebuild the code from it.
type ChangeContent struct {
	// Summary is the agent's own words. Patch is taken by Reel from Base to Tree.
	Summary, Base, Tree, Patch string
}

// The form is one text. The summary and the patch are given with their length in bytes, so
// nothing written inside one can pass for a boundary.
//
//	reel-change 1
//	base <commit>
//	tree <tree>
//	summary <bytes>
//	<summary>
//	patch <bytes>
//	<patch>
const changeHead = "reel-change 1\n"

// EncodeChange writes a change artifact.
func EncodeChange(c ChangeContent) ([]byte, error) {
	switch {
	case !objectName(c.Base) || !objectName(c.Tree):
		return nil, errors.New("artifacts: the change does not name its base commit and tree in full")
	case blank(c.Summary):
		return nil, errors.New("artifacts: the change has no summary")
	case c.Patch == "":
		return nil, errors.New("artifacts: the change has no patch")
	case !utf8.ValidString(c.Summary) || !utf8.ValidString(c.Patch):
		return nil, errors.New("artifacts: the change is not text")
	}
	return fmt.Appendf(nil, "%sbase %s\ntree %s\nsummary %d\n%s\npatch %d\n%s",
		changeHead, c.Base, c.Tree, len(c.Summary), c.Summary, len(c.Patch), c.Patch), nil
}

// ParseChange reads a change artifact and refuses anything EncodeChange would not have written.
func ParseChange(content []byte) (ChangeContent, error) {
	bad := errors.New("artifacts: the change is not in its form")
	rest, ok := strings.CutPrefix(string(content), changeHead)
	if !ok {
		return ChangeContent{}, bad
	}
	line := func(name string) string {
		head, tail, found := strings.Cut(rest, "\n")
		value, named := strings.CutPrefix(head, name+" ")
		ok, rest = ok && found && named, tail
		return value
	}
	block := func(name string) string {
		n, err := strconv.Atoi(line(name))
		if ok = ok && err == nil && n >= 0 && n <= len(rest); !ok {
			return ""
		}
		value := rest[:n]
		rest = rest[n:]
		return value
	}
	c := ChangeContent{Base: line("base"), Tree: line("tree")}
	c.Summary = block("summary")
	rest, _ = strings.CutPrefix(rest, "\n")
	c.Patch = block("patch")
	if !ok {
		return ChangeContent{}, bad
	}
	// Writing it again settles every other way to differ: a tail, a missing break, a padded length.
	again, err := EncodeChange(c)
	if err != nil {
		return ChangeContent{}, err
	}
	if !bytes.Equal(again, content) {
		return ChangeContent{}, bad
	}
	return c, nil
}

// objectName reports whether s is a whole git object name, of either hash.
func objectName(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}
