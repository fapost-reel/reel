package secrets

import (
	"bytes"
	"errors"
	"regexp"
)

// slackUser is the form of a token of Slack that acts as a person and does not run out.
var slackUser = regexp.MustCompile(`^xoxp-[A-Za-z0-9-]{10,250}$`)

// CheckSlack says why a value is no token of a person in Slack. It never quotes the value.
func CheckSlack(value []byte) error {
	switch {
	case bytes.HasPrefix(value, []byte("xoxb-")):
		return errors.New("this is the token of a bot; copy the User OAuth Token, which begins with xoxp-")
	case bytes.HasPrefix(value, []byte("xoxe")):
		return errors.New("this token runs out in 12 hours; turn token rotation off in the settings of the Slack app and install it anew")
	case !slackUser.Match(value):
		return errors.New("this has not the form of a User OAuth Token, which begins with xoxp-")
	}
	return nil
}
