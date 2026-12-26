package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/domain/nodes"
)

// socketsDir holds the sockets of the conversations, in the data directory. Its name is short: the
// whole path of a socket has to fit in about a hundred bytes.
const socketsDir = "c"

// toolSockets gives each conversation about a project a socket of its own, which serves the tools
// bound to it. An agent's sandbox is let to that one socket and to neither of the daemon's.
type toolSockets struct {
	data    string
	handler *tools.Handler
}

func newSockets(data string, handler *tools.Handler) *toolSockets { return &toolSockets{data, handler} }

// Open listens on a new socket, open to the owner alone, until close.
func (s *toolSockets) Open(project nodes.Project, conversation string) (string, func() error, error) {
	// The sandbox knows real paths only.
	data, err := filepath.EvalSymlinks(s.data)
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(data, socketsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, strings.ToLower(rand.Text()[:12])+".sock")
	if len(path) >= len(syscall.RawSockaddrUnix{}.Path) {
		return "", nil, fmt.Errorf("the path %s is too long for a socket: give Reel a data directory with a shorter one", path)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return "", nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", nil, errors.Join(err, listener.Close())
	}
	server := &http.Server{Handler: s.handler.Bound(project, conversation), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	// Closing the listener takes the file away.
	return path, server.Close, nil
}

// Sweep removes the sockets an earlier daemon left.
func (s *toolSockets) Sweep() error {
	dir := filepath.Join(s.data, socketsDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var failed []error
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sock") {
			failed = append(failed, os.Remove(filepath.Join(dir, entry.Name())))
		}
	}
	return errors.Join(append(failed, err)...)
}
