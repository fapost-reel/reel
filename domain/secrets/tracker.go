package secrets

import (
	"errors"
	"regexp"
	"strings"

	"github.com/fapost-reel/reel/domain/tracker"
)

// ofTracker begins the names of the tokens of trackers. An address follows, for there is one token for each.
const ofTracker = "tracker "

// Tracker is the token by which the tracker at an address takes Reel for the person, which they paste on the page.
func Tracker(address string) Name { return Name(ofTracker + address) }

// TrackerAddress is the address whose token the name means, ok false for another secret and for no address.
func (n Name) TrackerAddress() (address string, ok bool) {
	address, ok = strings.CutPrefix(string(n), ofTracker)
	return address, ok && tracker.CheckAddress(address) == nil
}

// trackerToken holds no blank, quote or line break, so that a value of its form is one word of a header and of a
// command.
var trackerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/=:@-]{8,1000}$`)

// CheckTracker says why a value is no token of a tracker. It never quotes the value.
func CheckTracker(value []byte) error {
	if !trackerToken.Match(value) {
		return errors.New("this has not the form of a token: 8 to 1000 letters, digits and . _ ~ + / = : @ -, without the word before it, such as Bearer")
	}
	return nil
}
