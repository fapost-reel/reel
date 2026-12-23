package knowledge_test

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/knowledge"
)

type files = map[string]string

func blob(content string) string {
	sum := sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content))
	return hex.EncodeToString(sum[:])
}

// base is a commit of the files, read line by line. links are entries that are no regular file.
func base(all files, links ...string) knowledge.Base {
	b := knowledge.Base{Docs: map[string][]byte{}, Sources: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for path, content := range all {
		b.Tree[path] = knowledge.File{Object: blob(content), Regular: true}
		if strings.HasPrefix(path, ".ai/knowledge/") && strings.HasSuffix(path, ".md") {
			b.Docs[path] = []byte(content)
		} else {
			b.Sources[path] = []byte(content)
		}
	}
	for _, path := range links {
		b.Tree[path] = knowledge.File{Object: blob(path)}
		delete(b.Sources, path)
	}
	return b
}

const dir = ".ai/knowledge/"

var globals = files{dir + "GLOSSARY.md": "# G\n", dir + "ARCHITECTURE.md": "# A\n", dir + "RULES.md": "# R\n"}

// project is the globals with documents, each given by its path below the knowledge folder and
// its front matter.
func project(docs files, more ...files) files {
	all := files{}
	for path, content := range globals {
		all[path] = content
	}
	for path, front := range docs {
		all[dir+path] = "---\n" + front + "---\nbody of " + path + "\n"
	}
	for _, m := range more {
		for path, content := range m {
			all[path] = content
		}
	}
	return all
}

// feature is the front matter of a feature in force.
func feature(id string, more ...string) string {
	return "id: " + id + "\ntype: feature\nstatus: active\n" + strings.Join(slices.Concat(more, []string{""}), "\n")
}
