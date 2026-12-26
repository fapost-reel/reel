// Package prepared gives a test a copy of what was built once for all tests of its process, a git
// repository above all: a start of git costs some 10 ms, and building a repository takes a dozen.
package prepared

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Copy copies the folder from to the path to, where nothing is yet, with modes and times. The copy
// shares nothing that a write to either could reach.
func Copy(from, to string) error {
	// A clone of the whole folder is cheapest where the disk has one.
	if clone(from, to) == nil {
		return nil
	}
	if out, err := exec.Command("cp", "-pR", from, to).CombinedOutput(); err != nil {
		return fmt.Errorf("copy %s: %w: %s", from, err, out)
	}
	return nil
}

// Quiet turns git's maintenance off in the repository whose git directory this is: started in the
// background after a commit or a push, it changes files under a copy. The settings stand in the
// repository's config, as the receiver of a push takes none from the command, and go with a copy.
func Quiet(gitDir string) error {
	// Without O_CREATE: a wrong path is an error, and the file keeps its mode.
	f, err := os.OpenFile(filepath.Join(gitDir, "config"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString("[gc]\n\tauto = 0\n[maintenance]\n\tauto = false\n")
	return errors.Join(err, f.Close())
}

// Refresh has git take the files of a copied checkout for unchanged again: a copy has other inodes,
// and the next git that looks would rewrite the index while a test compares .git.
func Refresh(checkout string) error {
	cmd := exec.Command("git", "update-index", "-q", "--refresh")
	cmd.Dir = checkout
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + checkout, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("refresh %s: %w: %s", checkout, err, out)
	}
	return nil
}

// Rewrite puts new for old in the file at path, which keeps its mode: a repository that was built
// elsewhere names its neighbours there.
func Rewrite(path, old, new string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte(old)) {
		return fmt.Errorf("%s does not name %s", path, old)
	}
	return os.WriteFile(path, bytes.ReplaceAll(data, []byte(old), []byte(new)), 0o600)
}
