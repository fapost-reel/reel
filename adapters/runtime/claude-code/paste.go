package claudecode

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/executors"
)

// Refusals of a paste, in words for the person.
var (
	errNoImage  = errors.New("Only png, jpeg, gif and webp images can be pasted.")
	errTooLarge = errors.New("The image is larger than 10 MB.")
	errOver     = errors.New("The conversation is over, so nothing can be pasted into it.")
)

// imageKind is the ending of an image's file by what its bytes begin with, "" for what is none of
// those the CLI attaches.
func imageKind(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return ".png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return ".jpg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return ".gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ".webp"
	}
	return ""
}

// Paste lays the image in the temporary folder of the state, which the sandbox of the conversation
// reads and which goes with it. It is written through the state's root and over nothing: the folder
// is the agent's to write, so a link may stand where the file would go.
func (c *conversation) Paste(image []byte) (string, error) {
	if len(image) > executors.PasteLimit {
		return "", errTooLarge
	}
	ext := imageKind(image)
	if ext == "" {
		return "", errNoImage
	}
	c.pasting.Lock()
	defer c.pasting.Unlock()
	if c.over {
		return "", errOver
	}
	for {
		c.pastes++
		name := fmt.Sprintf("tmp/paste-%d%s", c.pastes, ext)
		file, err := c.attempt.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) && c.pastes < 1000 {
			continue
		}
		if err == nil {
			_, err = file.Write(image)
			err = errors.Join(err, file.Close())
			if err != nil {
				_ = c.attempt.root.Remove(name)
			}
		}
		if err != nil {
			return "", fmt.Errorf("The image could not be saved: %w", err)
		}
		return filepath.Join(c.attempt.limits.State, filepath.FromSlash(name)), nil
	}
}
