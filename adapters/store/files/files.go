// Package files keeps the content of artifacts beside the database, one file for each content,
// named by its SHA-256.
package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// Dir is the directory's name inside Reel's data directory.
const Dir = "artifacts"

// Store keeps contents under a directory. It implements nodes.Content.
type Store struct{ dir string }

// New keeps contents in Dir inside Reel's data directory.
func New(data string) Store { return Store{filepath.Join(data, Dir)} }

func (s Store) path(digest string) string { return filepath.Join(s.dir, digest[:2], digest) }

// Put writes content and returns its digest once it would survive a crash: a temporary file,
// synced, renamed into place.
func (s Store) Put(_ context.Context, content []byte) (string, error) {
	digest := artifacts.Digest(content)
	path := s.path(digest)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	// The rename and the directories it needed are on disk only when the directories are.
	for dir := filepath.Dir(path); err == nil && dir != filepath.Dir(filepath.Dir(s.dir)); dir = filepath.Dir(dir) {
		err = syncDir(dir)
	}
	return digest, err
}

func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// Get reads a content and refuses one that is no longer what its name says.
func (s Store) Get(_ context.Context, digest string) ([]byte, error) {
	if !artifacts.IsDigest(digest) {
		return nil, fmt.Errorf("files: %q is not a digest", digest)
	}
	content, err := os.ReadFile(s.path(digest))
	if err != nil {
		return nil, err
	}
	if artifacts.Digest(content) != digest {
		return nil, fmt.Errorf("files: the content of %s was changed on disk", digest)
	}
	return content, nil
}
