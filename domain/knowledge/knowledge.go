// Package knowledge builds the knowledge part of a stage request from a project's
// .ai/knowledge at one commit.
package knowledge

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Files are the documents of .ai/knowledge by their path from the project's root.
type Files map[string][]byte

// The documents every stage is given whole, in this order.
var whole = []string{".ai/knowledge/RULES.md", ".ai/knowledge/ARCHITECTURE.md", ".ai/knowledge/GLOSSARY.md"}

// inForce reports whether a status is that of a document somebody accepted.
func inForce(status string) bool { return status == "active" || status == "accepted" }

// Build returns what a stage is told about the project: the three documents every stage is given,
// then one line for each other document in force. A document that is proposed, superseded or of
// any other status is not named. One of the three needs no front matter, as Jig writes them; any
// other document without a status is left out, because nobody is known to have accepted it.
func Build(files Files) []byte {
	var out bytes.Buffer
	for _, path := range whole {
		content, ok := files[path]
		if !ok {
			continue
		}
		if status, has := jigformat.ParseDocument(content).Get("status"); has && !inForce(status) {
			continue
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(content), "\ufeff"), "\r\n", "\n")
		fmt.Fprintf(&out, "## File: %s\n\n%s\n\n", path, strings.TrimRight(text, "\n"))
	}
	listed := false
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if slices.Contains(whole, path) || !strings.HasSuffix(path, ".md") {
			continue
		}
		d := jigformat.ParseDocument(files[path])
		if status, _ := d.Get("status"); !inForce(status) {
			continue
		}
		if !listed {
			listed = true
			out.WriteString("## Other documents\n\nRead each one whose paths match a file you rely on or change.\n\n")
		}
		kind, _ := d.Get("type")
		summary, _ := d.Get("summary")
		fmt.Fprintf(&out, "- `%s` (%s): %s", path, kind, summary)
		if paths, _ := d.List("paths"); len(paths) > 0 {
			fmt.Fprintf(&out, " Paths: `%s`", strings.Join(paths, "`, `"))
		}
		out.WriteByte('\n')
	}
	return out.Bytes()
}
