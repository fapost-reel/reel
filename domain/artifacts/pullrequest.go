package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// PullRequestContent is what the ship stage leaves: where the work went. URL and Number are empty
// when the run was to stop at its branch, and Local says that the branch is in the project's own
// repository and nothing was sent.
type PullRequestContent struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Local  bool   `json:"local"`
	// LeftOut are new files of the tree that no verified change holds. They were not sent.
	LeftOut []string `json:"left_out"`
	// Version is what the commit does to the version the project declares.
	Version VersionChange `json:"version"`
}

// VersionChange is what a sent commit does to the version the project declares. File, Old and New
// are set for a raise. The zero value, which an artifact from before has, says that it is not known.
type VersionChange struct {
	Known bool   `json:"known"`
	File  string `json:"file"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// Holds reports whether the pull request waits for a person before its merge: it raises the
// version, or it cannot be told whether it does.
func (v VersionChange) Holds() bool { return !v.Known || v.File != "" }

// EncodePullRequest writes a pull request artifact.
func EncodePullRequest(p PullRequestContent) ([]byte, error) {
	if p.LeftOut == nil {
		p.LeftOut = []string{}
	}
	content, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	_, err = ParsePullRequest(content)
	return content, err
}

// ParsePullRequest reads a pull request artifact. Its address becomes a link on the page, so only
// an https one is taken.
func ParsePullRequest(content []byte) (PullRequestContent, error) {
	var p PullRequestContent
	d := json.NewDecoder(bytes.NewReader(content))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return PullRequestContent{}, fmt.Errorf("artifacts: the pull request is not in its form: %w", err)
	}
	if strings.TrimSpace(p.Branch) == "" || !objectName(p.Commit) {
		return PullRequestContent{}, errors.New("artifacts: the pull request lacks its branch or commit")
	}
	if p.URL == "" && p.Number == 0 {
		return p, nil
	}
	at, err := url.Parse(p.URL)
	switch {
	case p.Local:
		return PullRequestContent{}, errors.New("artifacts: a branch that was not sent has no pull request")
	case err != nil || at.Scheme != "https" || at.Host == "" || at.User != nil:
		return PullRequestContent{}, errors.New("artifacts: the pull request has no https address")
	case p.Number < 1:
		return PullRequestContent{}, errors.New("artifacts: the pull request lacks its number")
	}
	return p, nil
}
