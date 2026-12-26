package daemon

// Two Reels may run on one Mac, the lines stable and next. Each asks the other over its socket what
// it must keep away from.

import "context"

// Line is which of the two a daemon is.
type Line string

const (
	Stable Line = "stable"
	Next   Line = "next"
)

// NextMark is the file in a data directory that holds next's records.
const NextMark = "next"

// aboutPath asks a daemon what it is.
const aboutPath = "/about"

// About is what a daemon tells the other line.
type About struct {
	Line Line `json:"line"`
	// Build is the commit it was made from, "" for a build that carries none.
	Build string `json:"build"`
	// Version is what its program says of itself, "0.1.0+abc1234", and Release the number where it
	// is a release, else "". An older daemon says neither.
	Version string `json:"version"`
	Release string `json:"release"`
	// Address is where its page is served.
	Address string `json:"address"`
	// Ports are those of the page and of Reverb, none while one is not known.
	Ports []int `json:"ports"`
	// Projects are the folders of its projects.
	Projects []string `json:"projects"`
}

// About asks the daemon what it is. Every error means that it gives no answer: none runs, or one
// that does not know the question.
func (c *Client) About(ctx context.Context) (out About, err error) {
	err = c.post(ctx, aboutPath, nil, &out)
	return out, err
}
