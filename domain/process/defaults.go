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

// defaultText is an embedded default by its name under defaults/, or nil when there is none.
func defaultText(name string) []byte {
	b, err := defaults.ReadFile("defaults/" + name)
	if err != nil {
		return nil
	}
	return b
}
