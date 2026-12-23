package artifacts

import "testing"

func TestAPullRequestHoldsItsMergeUnlessNoRaiseIsKnown(t *testing.T) {
	// What a run sent before Reel looked at the version.
	old, err := ParsePullRequest([]byte(`{"url":"","number":0,"branch":"b","commit":"0000000000000000000000000000000000000000","local":false,"left_out":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !old.Version.Holds() {
		t.Error("a record from before is read as no raise")
	}
	for name, c := range map[string]struct {
		version VersionChange
		holds   bool
	}{
		"not looked at": {VersionChange{}, true},
		"no raise":      {VersionChange{Known: true}, false},
		"a raise":       {VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"}, true},
	} {
		content, err := EncodePullRequest(PullRequestContent{Branch: "b", Commit: "0000000000000000000000000000000000000000", Version: c.version})
		if err != nil {
			t.Fatal(err)
		}
		p, err := ParsePullRequest(content)
		if err != nil || p.Version != c.version || p.Version.Holds() != c.holds {
			t.Errorf("%s: %+v %v, holds %v", name, p.Version, err, p.Version.Holds())
		}
	}
}
