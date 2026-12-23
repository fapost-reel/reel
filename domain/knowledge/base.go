// Package knowledge chooses the documents of a project's .ai/knowledge that a stage is told
// about, and holds the rules by which they are checked and decided. It ports Jig's.
package knowledge

import "errors"

// Base is what one commit of a project holds that its knowledge is chosen and judged by.
type Base struct {
	// Docs are the Markdown files of .ai/knowledge by their path from the project's root.
	Docs map[string][]byte
	// Sources are the files that documents link with "source:", by the path in Tree.
	Sources map[string][]byte
	// Tree holds every path of the commit.
	Tree map[string]File
	// YAML reads the block between the fences. Without it documents are read line by line.
	YAML func(block []byte) YAML
}

// File is an entry of the commit's tree.
type File struct {
	// Object is the hash of the blob.
	Object string
	// Regular is false for a link and a submodule.
	Regular bool
}

// YAML is what a YAML reader makes of a frontmatter block.
type YAML struct {
	// Scalars and Lists are the fields, every scalar as text. Both are empty when Refused is not.
	Scalars map[string]string
	Lists   map[string][]string
	// Refused are the faults that make the block unreadable, Unquoted the values that are read
	// whole and only want quotes.
	Refused, Unquoted []Fault
}

// Fault is one fault of a frontmatter. Line is the line of the file, 0 when there is none.
type Fault struct {
	Line   int
	Reason string
}

// ErrInvalid reports knowledge that a request or a decision is refused for. The text is Jig's.
var ErrInvalid = errors.New("invalid knowledge")

// Refusal is knowledge that is refused for a reason, which wraps ErrInvalid.
func Refusal(reason string) error { return refusal(reason) }

type refusal string

func (r refusal) Error() string        { return string(r) }
func (r refusal) Is(target error) bool { return target == ErrInvalid }
