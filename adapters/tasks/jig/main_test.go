package jig

import (
	"fmt"
	"os"
	"testing"
)

// nodeCache keeps what Node compiled of Jig for the next start, which is then a quarter cheaper.
var nodeCache string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "reel-node")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	nodeCache = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
