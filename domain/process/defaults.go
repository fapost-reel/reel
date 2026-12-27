package process

import (
	"embed"
	"slices"
)

//go:embed defaults
var defaults embed.FS

// DefaultFile is Reel's own process file, as written. The adapter that reads a project's file
// decodes this one with the same code.
func DefaultFile() []byte { return slices.Clone(defaultText("process.yaml")) }

// Dialog is what the agent of a conversation about a new task is told. No stage has it, and a
// project cannot replace it: Reel reads the result it asks for.
func Dialog() []byte { return slices.Clone(defaultText("dialog.md")) }

// Discuss is what the agent of a conversation about a stage of a run is told. As with Dialog, a
// project cannot replace it.
func Discuss() []byte { return slices.Clone(defaultText("discuss.md")) }

// Reading is what the agent that reads a folder being connected is told. A project cannot replace it: a
// folder has none, and Reel reads the result it asks for.
func Reading() []byte { return slices.Clone(defaultText("reading.md")) }

// defaultText is an embedded default by its name under defaults/, or nil when there is none.
func defaultText(name string) []byte {
	b, err := defaults.ReadFile("defaults/" + name)
	if err != nil {
		return nil
	}
	return b
}
