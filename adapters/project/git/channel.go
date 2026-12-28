package git

import (
	"bytes"
	"context"
	"fmt"
	"regexp"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
)

// slackID is the form of the id of a channel of Slack. The key of the section names the service, and only this adapter
// knows of it.
var slackID = regexp.MustCompile(`^[CG][A-Z0-9]{2,40}$`)

// Channel is the section channel of the project's process file at a commit, false when there is none. It is read
// apart, as the board is.
func (s Source) Channel(ctx context.Context, root, commit string) (external.DeclaredChannel, bool, error) {
	var none external.DeclaredChannel
	content, found, err := s.committed(ctx, root, commit, process.ProjectPath, external.ErrChannel)
	// A file that does not name the section has none, though the rest of it cannot be read.
	if err != nil || !found || !bytes.Contains(content, []byte("channel")) {
		return none, false, err
	}
	var file struct {
		Channel struct {
			Slack                    string `yaml:"slack"`
			external.DeclaredChannel `yaml:",inline"`
		} `yaml:"channel"`
		Rest map[string]any `yaml:",inline"`
	}
	found, err = decodeSection(content, "channel", &file, func(why any) error {
		return fmt.Errorf("%w: %s: %v", external.ErrChannel, external.ChannelSection, why)
	})
	if err != nil || !found {
		return none, false, err
	}
	section := file.Channel.DeclaredChannel
	section.ID = file.Channel.Slack
	// Before the form of the id, which is quoted: this refuses a secret in its place.
	if err := section.Check(); err != nil {
		return none, false, err
	}
	if !slackID.MatchString(section.ID) {
		return none, false, fmt.Errorf("%w: %s: slack: %q: write the id of the channel, such as C0123ABCD; Slack shows it at the end of what it tells about the channel", external.ErrChannel, external.ChannelSection, section.ID)
	}
	return section, true, nil
}
